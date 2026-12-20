import { formatCompactINR, formatWholeINR } from '@/lib/format';
import { isExpenseRowFinished } from '@/components/tally/tally-expense-helpers';
import type { DashboardOverview } from '@/services/dashboard-settings-service';
import type { BackupHealthStatus } from '@/services/data-ops-service';
import type { TransitShipmentReport } from '@/services/shipment-invoice-service';
import {
  FINISHED_ENTRY_STATUSES,
  type TallyExpenseQueueRow,
  type TallyPushQueueRow,
} from '@/services/tally-service';
import type { OperationsOverview } from '@/services/workflow-service';
import type { SystemHealthSummary } from '@/services/health-service';
import type { CEPASavingsReport } from '@/types/cepa';
import type { Company } from '@/types/company';
import type { RoDTEPScrip } from '@/types/rodtep';

export type SuggestionPriority = 'urgent' | 'recommended' | 'optimization' | 'onboarding';

export type SuggestionActionType =
  | { kind: 'navigate'; path: string }
  | { kind: 'run-backup' }
  | { kind: 'detect-exceptions' }
  | { kind: 'rebuild-snapshot' };

export interface DashboardSuggestion {
  id: string;
  priority: SuggestionPriority;
  category: string;
  title: string;
  description: string;
  metricBadge?: string;
  actionLabel: string;
  action: SuggestionActionType;
}

export interface DashboardDerivedMetrics {
  effectiveDutyRatePct: number;
  expenseGstInr: number;
  totalLandedExposureInr: number;
  expenseToImportPct: number;
  boeCompletionPct: number;
  shipmentCompletionPct: number;
  supplierActivePct: number;
  rodtepActiveCount: number;
  rodtepAvailableInr: number;
  rodtepExpiringSoonCount: number;
}

export { formatCompactINR, formatWholeINR };

export function getTimeGreeting(date: Date = new Date()): string {
  const hour = date.getHours();
  if (hour < 12) return 'Good morning';
  if (hour < 17) return 'Good afternoon';
  return 'Good evening';
}

export function resolveAlertTarget(navigationTarget: string): string {
  if (!navigationTarget) return '/';
  if (navigationTarget === '/data-ops') return '/database';
  return navigationTarget;
}

export function getPendingTallyExpenseRows(rows: TallyExpenseQueueRow[]): TallyExpenseQueueRow[] {
  return rows.filter((row) => !row.isLegacy && (!isExpenseRowFinished(row) || row.changedAfterPush));
}

export function isTallyShipmentRowPending(row: TallyPushQueueRow): boolean {
  return (
    !FINISHED_ENTRY_STATUSES.has(row.boeStatus) ||
    !FINISHED_ENTRY_STATUSES.has(row.invoiceStatus) ||
    row.changedAfterPush
  );
}

export function isTallyBOEVoucherPending(row: TallyPushQueueRow): boolean {
  return !FINISHED_ENTRY_STATUSES.has(row.boeStatus) || row.boeChangedAfterPush;
}

export function isTallyPurchaseInvoicePending(row: TallyPushQueueRow): boolean {
  return !FINISHED_ENTRY_STATUSES.has(row.invoiceStatus) || row.invoiceChangedAfterPush;
}

export function getPendingTallyShipmentRows(
  rows: TallyPushQueueRow[],
  filter: 'all' | 'boe' | 'invoice' = 'all',
): TallyPushQueueRow[] {
  if (filter === 'boe') {
    return rows.filter(isTallyBOEVoucherPending);
  }
  if (filter === 'invoice') {
    return rows.filter(isTallyPurchaseInvoicePending);
  }
  return rows.filter(isTallyShipmentRowPending);
}

const AUDIT_TABLE_LABELS: Record<string, string> = {
  shipments: 'Shipment',
  invoices: 'Invoice',
  invoice_lines: 'Invoice Line',
  boe_calculations: 'BOE Calc',
  boe_details: 'BOE Record',
  expense_invoices: 'Expense Bill',
  expenses: 'Expense Line',
  tally_voucher_logs: 'Tally BOE/Inv',
  tally_expense_logs: 'Tally Expense',
  suppliers: 'Supplier',
  items: 'Item Master',
  rodtep_scrips: 'RoDTEP Scrip',
  purchase_orders: 'Purchase Order',
  payments: 'Payment',
  dashboard_kpi_snapshot: 'KPI Snapshot',
};

export function formatAuditTableLabel(tableName: string): string {
  const key = (tableName || '').trim().toLowerCase();
  return AUDIT_TABLE_LABELS[key] || tableName || 'Record';
}

export function getCurrentIndianFY(date: Date = new Date()): string {
  const yr = date.getMonth() < 3 ? date.getFullYear() - 1 : date.getFullYear();
  return `${yr}-${String((yr + 1) % 100).padStart(2, '0')}`;
}

export function computeDerivedMetrics(
  overview: DashboardOverview,
  rodtepScrips: RoDTEPScrip[] = [],
): DashboardDerivedMetrics {
  const k = overview.kpis;
  const effectiveDutyRatePct =
    k.totalImportValueInr > 0 ? (k.totalCustomsDutyInr / k.totalImportValueInr) * 100 : 0;
  const expenseGstInr = Math.max(0, k.totalGrossExpensesInr - k.totalBasicExpensesInr);
  const totalLandedExposureInr =
    k.totalImportValueInr + k.totalCustomsDutyInr + k.totalBasicExpensesInr;
  const expenseToImportPct =
    k.totalImportValueInr > 0 ? (k.totalBasicExpensesInr / k.totalImportValueInr) * 100 : 0;

  const totalBoes = k.reconciledBoes + k.pendingBoes;
  const boeCompletionPct = totalBoes > 0 ? (k.reconciledBoes / totalBoes) * 100 : 0;
  const shipmentCompletionPct =
    k.totalShipments > 0 ? (k.completedShipments / k.totalShipments) * 100 : 0;
  const supplierActivePct =
    k.totalSuppliers > 0 ? (k.activeSuppliers / k.totalSuppliers) * 100 : 0;

  const activeScrips = rodtepScrips.filter((s) => s.status === 'ACTIVE' && s.netAvailableInr > 0);
  const rodtepAvailableInr = activeScrips.reduce((sum, s) => sum + (s.netAvailableInr || 0), 0);
  const rodtepExpiringSoonCount = activeScrips.filter(
    (s) => typeof s.daysToExpiry === 'number' && s.daysToExpiry >= 0 && s.daysToExpiry <= 30,
  ).length;

  return {
    effectiveDutyRatePct,
    expenseGstInr,
    totalLandedExposureInr,
    expenseToImportPct,
    boeCompletionPct,
    shipmentCompletionPct,
    supplierActivePct,
    rodtepActiveCount: activeScrips.length,
    rodtepAvailableInr,
    rodtepExpiringSoonCount,
  };
}

export function buildExecutiveBriefing(
  overview: DashboardOverview,
  derived: DashboardDerivedMetrics,
  backupHealth: BackupHealthStatus | null,
  transitReport: TransitShipmentReport | null,
): string {
  const k = overview.kpis;
  if (k.totalShipments === 0 && k.totalSuppliers === 0) {
    return 'Your encrypted workspace is initialized and ready. Add your first supplier or launch the Shipment Wizard to start tracking imports, customs duties, and landed costs.';
  }

  const parts: string[] = [];
  if (k.pendingShipments > 0) {
    const delayed = transitReport?.summary?.delayed ?? k.overdueEtaCount;
    parts.push(
      delayed > 0
        ? `${k.pendingShipments} active shipment${k.pendingShipments === 1 ? '' : 's'} in pipeline (${delayed} past ETA requiring attention)`
        : `${k.pendingShipments} active shipment${k.pendingShipments === 1 ? '' : 's'} progressing on schedule`,
    );
  } else if (k.completedShipments > 0) {
    parts.push(`All ${k.completedShipments} recorded shipments are closed or delivered`);
  }

  if (k.shipmentsMissingBoe > 0 || k.shipmentsMissingExpense > 0) {
    const docGaps: string[] = [];
    if (k.shipmentsMissingBoe > 0) docGaps.push(`${k.shipmentsMissingBoe} awaiting BOE`);
    if (k.shipmentsMissingExpense > 0) docGaps.push(`${k.shipmentsMissingExpense} missing expenses`);
    parts.push(docGaps.join(' and '));
  }

  if (k.totalImportValueInr > 0) {
    parts.push(
      `effective customs duty averages ${derived.effectiveDutyRatePct.toFixed(1)}% across ${formatCompactINR(k.totalImportValueInr)} assessable value`,
    );
  }

  if (backupHealth && backupHealth.status !== 'HEALTHY') {
    parts.push(`backup posture is ${backupHealth.status.toLowerCase()}`);
  }

  if (parts.length === 0) {
    return 'All monitored customs, logistics, and recovery workflows are operating within normal thresholds.';
  }

  const joined = parts.join('; ');
  return joined.charAt(0).toUpperCase() + joined.slice(1) + '.';
}

export interface SuggestionBuilderInput {
  overview: DashboardOverview;
  derived: DashboardDerivedMetrics;
  backupHealth: BackupHealthStatus | null;
  transitReport: TransitShipmentReport | null;
  cepaReport: CEPASavingsReport | null;
  opsOverview: OperationsOverview | null;
  systemHealth: SystemHealthSummary | null;
  currentCompany: Company | null;
  canWrite: boolean;
  canBackup: boolean;
  canOpsCenter: boolean;
}

export function buildDashboardSuggestions({
  overview,
  derived,
  backupHealth,
  transitReport,
  cepaReport,
  opsOverview,
  systemHealth,
  currentCompany,
  canWrite,
  canBackup,
  canOpsCenter,
}: SuggestionBuilderInput): DashboardSuggestion[] {
  const k = overview.kpis;
  const suggestions: DashboardSuggestion[] = [];

  // 1. Critical Backup Readiness
  if (backupHealth && (backupHealth.status === 'CRITICAL' || backupHealth.status === 'WARNING')) {
    suggestions.push({
      id: 'backup-posture',
      priority: backupHealth.status === 'CRITICAL' ? 'urgent' : 'recommended',
      category: 'Disaster Recovery',
      title:
        backupHealth.status === 'CRITICAL'
          ? 'Create your first verified encrypted backup'
          : 'Refresh encrypted backup restore point',
      description:
        backupHealth.message ||
        'Maintain an up-to-date .imbk2 encrypted restore point to protect local SQLCipher records.',
      metricBadge: `${backupHealth.verifiedBackups}/${backupHealth.totalBackups} verified`,
      actionLabel: canBackup ? 'Run Verified Backup' : 'Open Backups',
      action: canBackup ? { kind: 'run-backup' } : { kind: 'navigate', path: '/database' },
    });
  }

  // 2. Overdue ETAs / Delayed Shipments
  const delayedCount = Math.max(k.overdueEtaCount, transitReport?.summary?.delayed ?? 0);
  if (delayedCount > 0) {
    suggestions.push({
      id: 'overdue-eta',
      priority: 'urgent',
      category: 'Logistics & Transit',
      title: `Follow up on ${delayedCount} shipment${delayedCount === 1 ? '' : 's'} past ETA`,
      description:
        'Verify vessel/airway arrival dates, update container movement milestones, or record final delivery dates in Transit Tracker.',
      metricBadge: `${delayedCount} overdue`,
      actionLabel: 'Open Transit Tracker',
      action: { kind: 'navigate', path: '/transit-shipments' },
    });
  }

  // 3. Overdue Open Cover Insurance Policy Numbers (>reminderDays since intimation email)
  if (k.overdueInsurancePolicyCount > 0) {
    const overdueIns = k.overdueInsurancePolicyCount;
    const reminderDays =
      k.overdueInsuranceReminderDays && k.overdueInsuranceReminderDays > 0
        ? k.overdueInsuranceReminderDays
        : 7;
    suggestions.push({
      id: 'overdue-insurance-policy',
      priority: 'urgent',
      category: 'Open Cover Insurance',
      title: `Record Policy No. for ${overdueIns} shipment${overdueIns === 1 ? '' : 's'} with overdue insurance`,
      description: `Open Cover intimation email was sent over ${reminderDays} days ago without a recorded Policy No. Follow up with the insurer and update the shipment.`,
      metricBadge: `${overdueIns} overdue`,
      actionLabel: 'View Overdue Insurance',
      action: { kind: 'navigate', path: '/shipments?insuranceFilter=overdue' },
    });
  }

  // 3. SLA Breaches / Open Exceptions / Incidents
  if (k.slaBreachCount > 0 || k.openIncidentCount > 0 || (opsOverview?.forecasts?.length ?? 0) > 0) {
    suggestions.push({
      id: 'ops-exceptions',
      priority: 'urgent',
      category: 'Workflow Governance',
      title:
        k.slaBreachCount > 0
          ? `Resolve ${k.slaBreachCount} SLA-breached workflow exception${k.slaBreachCount === 1 ? '' : 's'}`
          : `Inspect ${k.openIncidentCount || k.openExceptionCount} active workflow alert${(k.openIncidentCount || k.openExceptionCount) === 1 ? '' : 's'}`,
      description:
        'Review automated exception escalations, incident notes, and resolution gates in Operations Center.',
      metricBadge: `Health ${k.workflowHealthScore.toFixed(1)}/100`,
      actionLabel: canOpsCenter ? 'Open Operations Center' : 'View Shipments',
      action: canOpsCenter
        ? { kind: 'navigate', path: '/admin/operations-center' }
        : { kind: 'navigate', path: '/shipments' },
    });
  }

  // 4. Shipments Missing BOE Calculation
  if (k.shipmentsMissingBoe > 0) {
    suggestions.push({
      id: 'missing-boe',
      priority: 'recommended',
      category: 'Customs Compliance',
      title: `Complete BOE duty calculations for ${k.shipmentsMissingBoe} shipment${k.shipmentsMissingBoe === 1 ? '' : 's'}`,
      description:
        'Calculate assessable value, BCD, SWS, and IGST in BOE Entry to finalize customs duty liabilities.',
      metricBadge: `${k.shipmentsMissingBoe} pending BOE`,
      actionLabel: canWrite ? 'Calculate in BOE Entry' : 'View BOE Registry',
      action: { kind: 'navigate', path: canWrite ? '/boe-entry' : '/boe' },
    });
  }

  // 5. Shipments Missing Import Expenses
  if (k.shipmentsMissingExpense > 0) {
    suggestions.push({
      id: 'missing-expense',
      priority: 'recommended',
      category: 'Landed Costing',
      title: `Log freight & CHA expenses for ${k.shipmentsMissingExpense} shipment${k.shipmentsMissingExpense === 1 ? '' : 's'}`,
      description:
        'Unrecorded service provider bills understate per-unit landed cost and delay GST input credit tracking.',
      metricBadge: `${k.shipmentsMissingExpense} missing bills`,
      actionLabel: 'Open Expenses Ledger',
      action: { kind: 'navigate', path: '/expenses' },
    });
  }

  // 6. Pending BOEs awaiting reconciliation
  if (k.pendingBoes > 0) {
    suggestions.push({
      id: 'pending-boe-reconcile',
      priority: 'recommended',
      category: 'BOE Reconciliation',
      title: `Reconcile ${k.pendingBoes} pending Bill${k.pendingBoes === 1 ? '' : 's'} of Entry`,
      description:
        'Cross-verify ICEGATE assessment values and challan payments before freezing final landed cost allocations.',
      metricBadge: `${derived.boeCompletionPct.toFixed(0)}% reconciled`,
      actionLabel: 'Review BOE Registry',
      action: { kind: 'navigate', path: '/boe' },
    });
  }

  // 7. RoDTEP Scrips Expiring or Unutilized Credit
  if (derived.rodtepExpiringSoonCount > 0) {
    suggestions.push({
      id: 'rodtep-expiring',
      priority: 'urgent',
      category: 'Duty Credits',
      title: `${derived.rodtepExpiringSoonCount} RoDTEP scrip${derived.rodtepExpiringSoonCount === 1 ? '' : 's'} expiring within 30 days`,
      description:
        'Allocate available RoDTEP duty credits against upcoming BCD liabilities before validity lapses.',
      metricBadge: `${formatCompactINR(derived.rodtepAvailableInr)} available`,
      actionLabel: 'Allocate RoDTEP Scrips',
      action: { kind: 'navigate', path: '/rodtep' },
    });
  } else if (derived.rodtepAvailableInr > 0) {
    suggestions.push({
      id: 'rodtep-available',
      priority: 'optimization',
      category: 'Duty Credits',
      title: `${formatCompactINR(derived.rodtepAvailableInr)} in active RoDTEP scrips ready to offset BCD`,
      description: `Across ${derived.rodtepActiveCount} active scrip${derived.rodtepActiveCount === 1 ? '' : 's'}. Apply credit during BOE entry or allocation.`,
      metricBadge: 'Duty Offset',
      actionLabel: 'Manage Scrips',
      action: { kind: 'navigate', path: '/rodtep' },
    });
  }

  // 8. CEPA / FTA Missed Opportunities or COO Compliance
  if (cepaReport?.kpis && cepaReport.kpis.missedOpportunityCount > 0) {
    suggestions.push({
      id: 'cepa-missed',
      priority: 'optimization',
      category: 'FTA / CEPA Savings',
      title: `Review ${cepaReport.kpis.missedOpportunityCount} potential CEPA preferential duty saving${cepaReport.kpis.missedOpportunityCount === 1 ? '' : 's'}`,
      description:
        'Eligible parts may qualify for preferential BCD rates with valid Certificate of Origin (COO) documentation.',
      metricBadge: formatCompactINR(cepaReport.kpis.missedOpportunityValueInr),
      actionLabel: 'Inspect CEPA Savings',
      action: { kind: 'navigate', path: '/cepa-savings' },
    });
  } else if (cepaReport?.kpis && cepaReport.kpis.cooMissingBoes > 0) {
    suggestions.push({
      id: 'cepa-coo-missing',
      priority: 'recommended',
      category: 'FTA Compliance',
      title: `Attach Certificate of Origin for ${cepaReport.kpis.cooMissingBoes} CEPA BOE${cepaReport.kpis.cooMissingBoes === 1 ? '' : 's'}`,
      description: 'Keep preferential customs clearance audit-ready with documented COO numbers and dates.',
      metricBadge: `${cepaReport.kpis.cooCompliancePercent.toFixed(0)}% COO compliant`,
      actionLabel: 'Open CEPA Audit',
      action: { kind: 'navigate', path: '/cepa-savings' },
    });
  }

  // 9. Company Profile Completeness (IEC / GSTIN)
  if (currentCompany && (!currentCompany.iecCode || !currentCompany.gstin)) {
    suggestions.push({
      id: 'company-profile',
      priority: 'onboarding',
      category: 'Company Setup',
      title: 'Complete corporate IEC & GSTIN profile metadata',
      description: `Add missing ${!currentCompany.iecCode ? 'IEC' : ''}${!currentCompany.iecCode && !currentCompany.gstin ? ' & ' : ''}${!currentCompany.gstin ? 'GSTIN' : ''} details for ${currentCompany.name} to streamline annexures and BOE headers.`,
      actionLabel: 'Open Settings',
      action: { kind: 'navigate', path: '/settings' },
    });
  }

  // 10. Onboarding when empty workspace
  if (k.totalSuppliers === 0) {
    suggestions.push({
      id: 'onboard-supplier',
      priority: 'onboarding',
      category: 'Getting Started',
      title: 'Add your first international supplier',
      description:
        'Register supplier country, default currency, and contact details to unlock Shipment and Invoice Wizards.',
      actionLabel: 'Add Supplier',
      action: { kind: 'navigate', path: '/suppliers' },
    });
  } else if (k.totalShipments === 0) {
    suggestions.push({
      id: 'onboard-shipment',
      priority: 'onboarding',
      category: 'Getting Started',
      title: 'Launch Shipment Wizard for your first import',
      description:
        'Guided end-to-end flow linking supplier, commercial invoice, Bill of Lading, BOE duty, and freight expenses.',
      actionLabel: 'Start Shipment Wizard',
      action: { kind: 'navigate', path: '/shipment-wizard' },
    });
  }

  // 11. Snapshot Freshness
  if (canWrite && k.totalShipments > 0 && !overview.lastSnapshotDate) {
    suggestions.push({
      id: 'snapshot-init',
      priority: 'optimization',
      category: 'KPI History',
      title: 'Capture your first daily KPI snapshot',
      description:
        'Persist an encrypted point-in-time operational snapshot for historical trend comparison.',
      actionLabel: 'Rebuild Snapshot',
      action: { kind: 'rebuild-snapshot' },
    });
  }

  // 13. Cloud sync / Mobile sync status insight
  if (systemHealth && !systemHealth.googleDriveConnected && canBackup) {
    suggestions.push({
      id: 'gdrive-sync',
      priority: 'optimization',
      category: 'Cloud Resilience',
      title: 'Connect Google Drive for off-site encrypted backups',
      description:
        'Pair local SQLCipher backups with automated off-site cloud replication for zero-loss recovery.',
      actionLabel: 'Configure Cloud Sync',
      action: { kind: 'navigate', path: '/database' },
    });
  }

  const order: Record<SuggestionPriority, number> = {
    urgent: 0,
    recommended: 1,
    onboarding: 2,
    optimization: 3,
  };
  return suggestions.sort((a, b) => order[a.priority] - order[b.priority]);
}
