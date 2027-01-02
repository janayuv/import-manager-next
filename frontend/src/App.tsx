import { lazy, Suspense, useEffect, useRef } from 'react';
import { HashRouter, Navigate, Route, Routes, useLocation } from 'react-router-dom';
import { toast } from 'sonner';
import { AppShell } from '@/components/layout/AppShell';
import { IdleTimeoutWarningDialog } from '@/components/auth/IdleTimeoutWarningDialog';
import { ErrorBoundary } from '@/components/layout/ErrorBoundary';
import { AppToaster } from '@/components/notifications/AppToaster';
import { LoadingState } from '@/components/ui/state-view';
import { AuthProvider, useAuth } from '@/contexts/AuthContext';
import { CompanyProvider } from '@/contexts/CompanyContext';
import { NotificationProvider } from '@/contexts/NotificationContext';
import { ThemeProvider } from '@/contexts/ThemeContext';
import { UnsavedChangesProvider } from '@/contexts/UnsavedChangesContext';
import { DashboardPage } from '@/pages/DashboardPage';
import { LoginPage } from '@/pages/LoginPage';
import { RequirePermission } from '@/pages/ModuleStagePage';
const SuppliersPage = lazy(() => import('@/pages/SuppliersPage').then((m) => ({ default: m.SuppliersPage })));
const ShipmentsPage = lazy(() => import('@/pages/ShipmentsPage').then((m) => ({ default: m.ShipmentsPage })));
const GmailAgentPage = lazy(() => import('@/pages/GmailAgentPage').then((m) => ({ default: m.GmailAgentPage })));
const ShipmentWizardPage = lazy(() => import('@/pages/ShipmentWizardPage').then((m) => ({ default: m.ShipmentWizardPage })));
const TransitShipmentsPage = lazy(() => import('@/pages/TransitShipmentsPage').then((m) => ({ default: m.TransitShipmentsPage })));
const InvoicesPage = lazy(() => import('@/pages/InvoicesPage').then((m) => ({ default: m.InvoicesPage })));
const InvoiceWizardPage = lazy(() => import('@/pages/InvoiceWizardPage').then((m) => ({ default: m.InvoiceWizardPage })));
const PurchaseOrdersPage = lazy(() => import('@/pages/PurchaseOrdersPage').then((m) => ({ default: m.PurchaseOrdersPage })));
const PaymentsPage = lazy(() => import('@/pages/PaymentsPage').then((m) => ({ default: m.PaymentsPage })));
const AdvanceReconciliationPage = lazy(() => import('@/pages/AdvanceReconciliationPage').then((m) => ({ default: m.AdvanceReconciliationPage })));
const ItemMasterPage = lazy(() => import('@/pages/ItemMasterPage').then((m) => ({ default: m.ItemMasterPage })));
const BOERegistryPage = lazy(() => import('@/pages/BOERegistryPage').then((m) => ({ default: m.BOERegistryPage })));
const BOEEntryPage = lazy(() => import('@/pages/BOEEntryPage').then((m) => ({ default: m.BOEEntryPage })));
const ReconciledBOEPage = lazy(() => import('@/pages/ReconciledBOEPage').then((m) => ({ default: m.ReconciledBOEPage })));
const CBICRatesPage = lazy(() => import('@/pages/CBICRatesPage').then((m) => ({ default: m.CBICRatesPage })));
const RoDTEPScripsPage = lazy(() => import('@/pages/RoDTEPScripsPage').then((m) => ({ default: m.RoDTEPScripsPage })));
const CEPASavingsPage = lazy(() => import('@/pages/CEPASavingsPage').then((m) => ({ default: m.CEPASavingsPage })));
const ExpensesPage = lazy(() => import('@/pages/ExpensesPage').then((m) => ({ default: m.ExpensesPage })));
const ExpenseReportsPage = lazy(() => import('@/pages/ExpenseReportsPage').then((m) => ({ default: m.ExpenseReportsPage })));
const LandedCostReportPage = lazy(() => import('@/pages/LandedCostReportPage').then((m) => ({ default: m.LandedCostReportPage })));
const PartPeriodAnalysisPage = lazy(() => import('@/pages/PartPeriodAnalysisPage').then((m) => ({ default: m.PartPeriodAnalysisPage })));
const MonthlyImportReportPage = lazy(() => import('@/pages/MonthlyImportReportPage').then((m) => ({ default: m.MonthlyImportReportPage })));
const MonthlyExpenseReportPage = lazy(() => import('@/pages/MonthlyExpenseReportPage').then((m) => ({ default: m.MonthlyExpenseReportPage })));
const DatabaseBackupsPage = lazy(() => import('@/pages/DatabaseBackupsPage').then((m) => ({ default: m.DatabaseBackupsPage })));
const RecycleBinPage = lazy(() => import('@/pages/RecycleBinPage').then((m) => ({ default: m.RecycleBinPage })));
const SettingsPage = lazy(() => import('@/pages/SettingsPage').then((m) => ({ default: m.SettingsPage })));
const TallyMappingPage = lazy(() => import('@/pages/TallyMappingPage').then((m) => ({ default: m.TallyMappingPage })));
const TallyPushPage = lazy(() => import('@/pages/TallyPushPage').then((m) => ({ default: m.TallyPushPage })));
const TallyExpensesPage = lazy(() => import('@/pages/TallyExpensesPage').then((m) => ({ default: m.TallyExpensesPage })));
const WorkspaceOverviewPage = lazy(() => import('@/pages/WorkspaceOverviewPage').then((m) => ({ default: m.WorkspaceOverviewPage })));
const ActivityLogPage = lazy(() => import('@/pages/admin/ActivityLogPage').then((m) => ({ default: m.ActivityLogPage })));
const UserActivityPage = lazy(() => import('@/pages/admin/UserActivityPage').then((m) => ({ default: m.UserActivityPage })));
const SecurityCenterPage = lazy(() => import('@/pages/admin/SecurityCenterPage').then((m) => ({ default: m.SecurityCenterPage })));
const RolesPermissionsPage = lazy(() => import('@/pages/admin/RolesPermissionsPage').then((m) => ({ default: m.RolesPermissionsPage })));
const AutomationRulesPage = lazy(() => import('@/pages/admin/AutomationRulesPage').then((m) => ({ default: m.AutomationRulesPage })));
const AutomationCenterPage = lazy(() => import('@/pages/admin/AutomationCenterPage').then((m) => ({ default: m.AutomationCenterPage })));
const OperationsCenterPage = lazy(() => import('@/pages/admin/OperationsCenterPage').then((m) => ({ default: m.OperationsCenterPage })));
const ErrorCenterPage = lazy(() => import('@/pages/admin/ErrorCenterPage').then((m) => ({ default: m.ErrorCenterPage })));
const SystemToolsPage = lazy(() => import('@/pages/admin/SystemToolsPage').then((m) => ({ default: m.SystemToolsPage })));
const SystemHealthPage = lazy(() => import('@/pages/admin/SystemHealthPage').then((m) => ({ default: m.SystemHealthPage })));

function PageFallback() {
  return <LoadingState label="Loading workspace module..." className="min-h-[300px]" />;
}

function RouteToastCleanup() {
  const { pathname, search } = useLocation();
  const prevRouteRef = useRef(`${pathname}${search}`);

  useEffect(() => {
    const nextRoute = `${pathname}${search}`;
    if (prevRouteRef.current !== nextRoute) {
      prevRouteRef.current = nextRoute;
      for (const active of toast.getToasts?.() ?? []) {
        if ('type' in active && active.type === 'error') {
          toast.dismiss(active.id);
        }
      }
    }
  }, [pathname, search]);

  return null;
}

function AuthenticatedRoutes() {
  const { loading, session } = useAuth();

  if (loading) {
    return (
      <LoadingState
        label="Initializing encrypted desktop workspace..."
        className="min-h-screen bg-background"
      />
    );
  }

  if (!session) {
    return <LoginPage />;
  }

  return (
    <HashRouter>
      <RouteToastCleanup />
      <ErrorBoundary fallbackTitle="Module Render Error">
        <Suspense fallback={<PageFallback />}>
          <Routes>
          <Route element={<AppShell />}>
            <Route index element={<DashboardPage />} />

          <Route path="suppliers" element={<SuppliersPage />} />
          <Route path="shipments" element={<ShipmentsPage />} />
          <Route
            path="gmail-agent"
            element={
              <RequirePermission permission="data.read">
                <GmailAgentPage />
              </RequirePermission>
            }
          />
          <Route
            path="shipment-wizard"
            element={
              <RequirePermission permission="data.read">
                <ShipmentWizardPage />
              </RequirePermission>
            }
          />
          <Route
            path="transit-shipments"
            element={
              <RequirePermission permission="data.read">
                <TransitShipmentsPage />
              </RequirePermission>
            }
          />
          <Route path="invoices" element={<InvoicesPage />} />
          <Route path="invoice-wizard" element={<InvoiceWizardPage />} />
          <Route
            path="purchase-orders"
            element={
              <RequirePermission permission="data.read">
                <PurchaseOrdersPage />
              </RequirePermission>
            }
          />
          <Route
            path="payments"
            element={
              <RequirePermission permission="data.read">
                <PaymentsPage />
              </RequirePermission>
            }
          />
          <Route
            path="advance-reconciliation"
            element={
              <RequirePermission permission="data.read">
                <AdvanceReconciliationPage />
              </RequirePermission>
            }
          />
          <Route path="items" element={<ItemMasterPage />} />
          <Route
            path="boe"
            element={
              <RequirePermission permission="data.read">
                <BOERegistryPage />
              </RequirePermission>
            }
          />
          <Route
            path="boe-entry"
            element={
              <RequirePermission permission="data.write">
                <BOEEntryPage />
              </RequirePermission>
            }
          />
          <Route
            path="reconciled-boe"
            element={
              <RequirePermission permission="data.read">
                <ReconciledBOEPage />
              </RequirePermission>
            }
          />
          <Route
            path="cbic-rates"
            element={
              <RequirePermission permission="data.read">
                <CBICRatesPage />
              </RequirePermission>
            }
          />
          <Route
            path="rodtep"
            element={
              <RequirePermission permission="data.read">
                <RoDTEPScripsPage />
              </RequirePermission>
            }
          />
          <Route
            path="cepa-savings"
            element={
              <RequirePermission permission="data.read">
                <CEPASavingsPage />
              </RequirePermission>
            }
          />
          <Route
            path="expenses"
            element={
              <RequirePermission permission="data.read">
                <ExpensesPage />
              </RequirePermission>
            }
          />
          <Route
            path="expense-reports"
            element={
              <RequirePermission permission="data.read">
                <ExpenseReportsPage />
              </RequirePermission>
            }
          />
          <Route
            path="reports/landed-cost"
            element={
              <RequirePermission permission="data.read">
                <LandedCostReportPage />
              </RequirePermission>
            }
          />
          <Route
            path="part-analysis"
            element={
              <RequirePermission permission="data.read">
                <PartPeriodAnalysisPage />
              </RequirePermission>
            }
          />
          <Route
            path="reports/part-analysis"
            element={
              <RequirePermission permission="data.read">
                <PartPeriodAnalysisPage />
              </RequirePermission>
            }
          />
          <Route
            path="reports/monthly-imports"
            element={
              <RequirePermission permission="data.read">
                <MonthlyImportReportPage />
              </RequirePermission>
            }
          />
          <Route
            path="reports/monthly-expenses"
            element={
              <RequirePermission permission="data.read">
                <MonthlyExpenseReportPage />
              </RequirePermission>
            }
          />
          <Route
            path="database"
            element={
              <RequirePermission permission="backup.create">
                <DatabaseBackupsPage />
              </RequirePermission>
            }
          />
          <Route
            path="recycle-bin"
            element={
              <RequirePermission permission="recycle_bin.view">
                <RecycleBinPage />
              </RequirePermission>
            }
          />
          <Route path="settings" element={<SettingsPage />} />
          <Route
            path="tally-push"
            element={
              <RequirePermission permission="data.read">
                <TallyPushPage />
              </RequirePermission>
            }
          />
          <Route
            path="tally-expenses"
            element={
              <RequirePermission permission="data.read">
                <TallyExpensesPage />
              </RequirePermission>
            }
          />
          <Route
            path="tally-mapping"
            element={
              <RequirePermission permission="data.read">
                <TallyMappingPage />
              </RequirePermission>
            }
          />

          <Route
            path="admin/security-center"
            element={
              <RequirePermission permission="security.session_read">
                <SecurityCenterPage />
              </RequirePermission>
            }
          />
          <Route
            path="admin/roles-permissions"
            element={
              <RequirePermission permission="role.read">
                <RolesPermissionsPage />
              </RequirePermission>
            }
          />
          <Route
            path="admin/activity-log"
            element={
              <RequirePermission permission="admin.activity_log">
                <ActivityLogPage />
              </RequirePermission>
            }
          />
          <Route
            path="admin/user-activity"
            element={
              <RequirePermission permission="admin.user_activity">
                <UserActivityPage />
              </RequirePermission>
            }
          />
          <Route
            path="admin/operations-center"
            element={
              <RequirePermission permission="automation.ops_center">
                <OperationsCenterPage />
              </RequirePermission>
            }
          />
          <Route
            path="admin/automation-center"
            element={
              <RequirePermission permission="automation.view">
                <AutomationCenterPage />
              </RequirePermission>
            }
          />
          <Route
            path="admin/automation-rules"
            element={
              <RequirePermission permission="automation.view">
                <AutomationRulesPage />
              </RequirePermission>
            }
          />
          <Route
            path="admin/system-health"
            element={
              <RequirePermission permission="admin.system_health">
                <SystemHealthPage />
              </RequirePermission>
            }
          />
          <Route
            path="admin/workspace-overview"
            element={
              <RequirePermission permission="admin.system_health">
                <WorkspaceOverviewPage />
              </RequirePermission>
            }
          />
          <Route
            path="admin/system-tools"
            element={
              <RequirePermission permission="admin.system_tools">
                <SystemToolsPage />
              </RequirePermission>
            }
          />
          <Route
            path="admin/error-center"
            element={
              <RequirePermission permission="admin.system_health">
                <ErrorCenterPage />
              </RequirePermission>
            }
          />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Route>
      </Routes>
    </Suspense>
  </ErrorBoundary>
  </HashRouter>
);
}

export function App() {
  return (
    <AuthProvider>
      <ThemeProvider>
        <CompanyProvider>
          <NotificationProvider>
            <UnsavedChangesProvider>
              <AuthenticatedRoutes />
              <IdleTimeoutWarningDialog />
              <AppToaster />
            </UnsavedChangesProvider>
          </NotificationProvider>
        </CompanyProvider>
      </ThemeProvider>
    </AuthProvider>
  );
}

export default App;
