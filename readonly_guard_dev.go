//go:build !production

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"log"
	"net/http"
	"os"
	"reflect"
	"sort"
	"sync"

	"github.com/janayuv/import-manager-next/backend/logging"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const wailsCallObjectID = 0

var internalWailsMethods = map[string]bool{
	"ServiceName":     true,
	"ServiceStartup":  true,
	"ServiceShutdown": true,
	"ServeHTTP":       true,
}

// readOnlyAllowedMethods is the strict ALLOW-list of bound Go service methods permitted
// when IMPORT_MANAGER_READ_ONLY=1 is set. Every method here has been audited to verify it
// performs no local DB mutations (other than optional session-expiry audit in GetMySession /
// GetSessionStatus), no disk writes/deletes, no Credential Manager writes/refreshes, and
// no outbound network requests. Everything else is blocked and logged.
var readOnlyAllowedMethods = map[string]bool{
	// AppService
	"main.AppService.CheckDatabaseHealth":    true,
	"main.AppService.GetActiveCompany":       true,
	"main.AppService.GetBootstrapInfo":       true,
	"main.AppService.GetMemoryStats":         true,
	"main.AppService.GetSystemHealthSummary": true,
	"main.AppService.ListCompanies":          true,
	"main.AppService.ListSchemaMigrations":   true,
	"main.AppService.ReportActivity":         true,

	// AI Service (local settings/key-hint/usage/vendor-memory read only; ListFreeModels/ListProviderModels contact external APIs)
	"github.com/janayuv/import-manager-next/backend/services/ai.Service.GetSettings":        true,
	"github.com/janayuv/import-manager-next/backend/services/ai.Service.GetUsageSummary":    true,
	"github.com/janayuv/import-manager-next/backend/services/ai.Service.ListVendorProfiles": true,
	"github.com/janayuv/import-manager-next/backend/services/ai.Service.ListVendorRules":    true,

	// AI Copilot ControlService (read-only history & run cancellation; SendMessage/Rename/Pin/Delete excluded)
	"github.com/janayuv/import-manager-next/backend/services/ai_copilot.ControlService.CancelRun":               true,
	"github.com/janayuv/import-manager-next/backend/services/ai_copilot.ControlService.GetConversationMessages": true,
	"github.com/janayuv/import-manager-next/backend/services/ai_copilot.ControlService.ListConversations":       true,

	// Audit QueryService
	"github.com/janayuv/import-manager-next/backend/services/audit.QueryService.QueryAuditLogs":        true,
	"github.com/janayuv/import-manager-next/backend/services/audit.QueryService.QueryUserActivityLogs": true,

	// Backup Service (local metadata read only)
	"github.com/janayuv/import-manager-next/backend/services/backup.Service.GetBackupHealth":          true,
	"github.com/janayuv/import-manager-next/backend/services/backup.Service.GetBackupsDirectory":      true,
	"github.com/janayuv/import-manager-next/backend/services/backup.Service.HasSavedBackupPassphrase": true,
	"github.com/janayuv/import-manager-next/backend/services/backup.Service.IsOperationRunning":       true,
	"github.com/janayuv/import-manager-next/backend/services/backup.Service.ListBackupSchedules":      true,
	"github.com/janayuv/import-manager-next/backend/services/backup.Service.ListBackups":              true,

	// BOE Service
	"github.com/janayuv/import-manager-next/backend/services/boe.Service.GetByID":              true,
	"github.com/janayuv/import-manager-next/backend/services/boe.Service.List":                 true,
	"github.com/janayuv/import-manager-next/backend/services/boe.Service.ListAttachments":      true,
	"github.com/janayuv/import-manager-next/backend/services/boe.Service.ListAttachmentsByBOE": true,

	// BOE Entry Service (ParseBOEDocument excluded: falls back to external AI HTTP call)
	"github.com/janayuv/import-manager-next/backend/services/boe_entry.Service.LoadCalculationContext": true,
	"github.com/janayuv/import-manager-next/backend/services/boe_entry.Service.LoadShipmentContext":    true,
	"github.com/janayuv/import-manager-next/backend/services/boe_entry.Service.PreviewCalculation":     true,

	// BOE Summary Service
	"github.com/janayuv/import-manager-next/backend/services/boe_summary.Service.GetByID": true,
	"github.com/janayuv/import-manager-next/backend/services/boe_summary.Service.List":    true,

	// CBIC Rates Service
	"github.com/janayuv/import-manager-next/backend/services/cbic_rates.Service.GetEffectiveRate": true,
	"github.com/janayuv/import-manager-next/backend/services/cbic_rates.Service.List":             true,

	// CEPA Service
	"github.com/janayuv/import-manager-next/backend/services/cepa.Service.GetCEPASavingsReport": true,

	// Company Service
	"github.com/janayuv/import-manager-next/backend/services/company.Service.GetActiveCompany": true,
	"github.com/janayuv/import-manager-next/backend/services/company.Service.GetActiveID":      true,
	"github.com/janayuv/import-manager-next/backend/services/company.Service.IsSwitching":      true,
	"github.com/janayuv/import-manager-next/backend/services/company.Service.ListCompanies":    true,

	// Dashboard Service (saveCached is skipped when IMPORT_MANAGER_READ_ONLY=1)
	"github.com/janayuv/import-manager-next/backend/services/dashboard.Service.GetNotificationFeed": true,
	"github.com/janayuv/import-manager-next/backend/services/dashboard.Service.GetOverview":         true,

	// Database Management Service
	"github.com/janayuv/import-manager-next/backend/services/database_management.Service.BrowseTable":           true,
	"github.com/janayuv/import-manager-next/backend/services/database_management.Service.GetOverviewStats":      true,
	"github.com/janayuv/import-manager-next/backend/services/database_management.Service.InspectLegacyDatabase": true,
	"github.com/janayuv/import-manager-next/backend/services/database_management.Service.ListBrowseableTables":  true,

	// Expense Reports Service
	"github.com/janayuv/import-manager-next/backend/services/expense_reports.Service.GetExpenseReport": true,

	// Expenses Service
	"github.com/janayuv/import-manager-next/backend/services/expenses.Service.GetExpenseInvoice":     true,
	"github.com/janayuv/import-manager-next/backend/services/expenses.Service.ListAllocationHistory": true,
	"github.com/janayuv/import-manager-next/backend/services/expenses.Service.ListAllocationRuns":    true,
	"github.com/janayuv/import-manager-next/backend/services/expenses.Service.ListAttachments":       true,
	"github.com/janayuv/import-manager-next/backend/services/expenses.Service.ListExpenseInvoices":   true,
	"github.com/janayuv/import-manager-next/backend/services/expenses.Service.ListExpenseTypes":      true,
	"github.com/janayuv/import-manager-next/backend/services/expenses.Service.ListServiceProviders":  true,
	"github.com/janayuv/import-manager-next/backend/services/expenses.Service.PreviewCalculation":    true,

	// Gmail Agent Service (local DB + Credential Manager presence check only; no sync or token refresh)
	"github.com/janayuv/import-manager-next/backend/services/gmail_agent.Service.GetAttachmentPayload":       true,
	"github.com/janayuv/import-manager-next/backend/services/gmail_agent.Service.GetConfig":                  true,
	"github.com/janayuv/import-manager-next/backend/services/gmail_agent.Service.GetOAuthStatus":             true,
	"github.com/janayuv/import-manager-next/backend/services/gmail_agent.Service.GetPendingCount":            true,
	"github.com/janayuv/import-manager-next/backend/services/gmail_agent.Service.GetProposalDetail":          true,
	"github.com/janayuv/import-manager-next/backend/services/gmail_agent.Service.ListPendingAttachmentPreps": true,
	"github.com/janayuv/import-manager-next/backend/services/gmail_agent.Service.ListProposals":              true,

	// Google Drive Service (ListBackups excluded: contacts Google Drive API and refreshes/overwrites OAuth tokens!)
	"github.com/janayuv/import-manager-next/backend/services/google_drive.Service.GetStatus":       true,
	"github.com/janayuv/import-manager-next/backend/services/google_drive.Service.IsUploadRunning": true,

	// Health Service
	"github.com/janayuv/import-manager-next/backend/services/health.Service.GetHealthSummary": true,

	// Insurance Service
	"github.com/janayuv/import-manager-next/backend/services/insurance.Service.GetConfig":                true,
	"github.com/janayuv/import-manager-next/backend/services/insurance.Service.GetForShipment":           true,
	"github.com/janayuv/import-manager-next/backend/services/insurance.Service.GetOverdueCount":          true,
	"github.com/janayuv/import-manager-next/backend/services/insurance.Service.ListOverdue":              true,
	"github.com/janayuv/import-manager-next/backend/services/insurance.Service.ListStatusesForShipments": true,

	// Invoice Service
	"github.com/janayuv/import-manager-next/backend/services/invoice.Service.GetDetail":                      true,
	"github.com/janayuv/import-manager-next/backend/services/invoice.Service.List":                           true,
	"github.com/janayuv/import-manager-next/backend/services/invoice.Service.ListActiveShipmentsForInvoicing": true,

	// Item Master Service
	"github.com/janayuv/import-manager-next/backend/services/item_master.Service.CheckPartNumber": true,
	"github.com/janayuv/import-manager-next/backend/services/item_master.Service.GetByID":         true,
	"github.com/janayuv/import-manager-next/backend/services/item_master.Service.List":            true,

	// Memory Service
	"github.com/janayuv/import-manager-next/backend/services/memory.Service.GetMemoryStats": true,
	"github.com/janayuv/import-manager-next/backend/services/memory.Service.ReportActivity": true,

	// Mobile Sync ControlService
	"github.com/janayuv/import-manager-next/backend/services/mobile_sync.ControlService.GetActiveDeviceCount": true,
	"github.com/janayuv/import-manager-next/backend/services/mobile_sync.ControlService.GetServerInfo":        true,
	"github.com/janayuv/import-manager-next/backend/services/mobile_sync.ControlService.IsEnabled":            true,

	// Options Service
	"github.com/janayuv/import-manager-next/backend/services/options.Service.ListAllOptions": true,
	"github.com/janayuv/import-manager-next/backend/services/options.Service.ListOptions":    true,

	// Payment & PO Service
	"github.com/janayuv/import-manager-next/backend/services/payment_po.Service.GetAdvanceReconciliation":     true,
	"github.com/janayuv/import-manager-next/backend/services/payment_po.Service.GetMaterialTracking":          true,
	"github.com/janayuv/import-manager-next/backend/services/payment_po.Service.GetPayment":                   true,
	"github.com/janayuv/import-manager-next/backend/services/payment_po.Service.GetPurchaseOrder":             true,
	"github.com/janayuv/import-manager-next/backend/services/payment_po.Service.ListInvoicePaymentCandidates":            true,
	"github.com/janayuv/import-manager-next/backend/services/payment_po.Service.ListInvoicePaymentCandidatesWithOptions": true,
	"github.com/janayuv/import-manager-next/backend/services/payment_po.Service.ListPayments":                 true,
	"github.com/janayuv/import-manager-next/backend/services/payment_po.Service.ListPurchaseOrders":           true,

	// Recycle Bin Service
	"github.com/janayuv/import-manager-next/backend/services/recycle_bin.Service.GetDeletedRecords":        true,
	"github.com/janayuv/import-manager-next/backend/services/recycle_bin.Service.GetOverview":              true,
	"github.com/janayuv/import-manager-next/backend/services/recycle_bin.Service.GetRecycleBinDeletedCount": true,
	"github.com/janayuv/import-manager-next/backend/services/recycle_bin.Service.GetRecycleBinHistory":     true,
	"github.com/janayuv/import-manager-next/backend/services/recycle_bin.Service.GetRetentionPolicy":       true,
	"github.com/janayuv/import-manager-next/backend/services/recycle_bin.Service.GetSoftDeleteTables":      true,
	"github.com/janayuv/import-manager-next/backend/services/recycle_bin.Service.InspectDeletedRecord":     true,
	"github.com/janayuv/import-manager-next/backend/services/recycle_bin.Service.QueryDeletedRecords":      true,

	// Reports Service
	"github.com/janayuv/import-manager-next/backend/services/reports.Service.GetLandedCostReport":               true,
	"github.com/janayuv/import-manager-next/backend/services/reports.Service.GetMonthlyExpenseReport":           true,
	"github.com/janayuv/import-manager-next/backend/services/reports.Service.GetMonthlyImportExcludedCategories": true,
	"github.com/janayuv/import-manager-next/backend/services/reports.Service.GetMonthlyImportReport":             true,
	"github.com/janayuv/import-manager-next/backend/services/reports.Service.GetPartPeriodAnalysis":              true,
	"github.com/janayuv/import-manager-next/backend/services/reports.Service.ListMonthlyExpenseLedgerMappings":  true,
	"github.com/janayuv/import-manager-next/backend/services/reports.Service.SearchParts":                        true,

	// RoDTEP Service
	"github.com/janayuv/import-manager-next/backend/services/rodtep.Service.GetBOEDebitReport":   true,
	"github.com/janayuv/import-manager-next/backend/services/rodtep.Service.GetBOEEvalContext":   true,
	"github.com/janayuv/import-manager-next/backend/services/rodtep.Service.GetPortSummary":      true,
	"github.com/janayuv/import-manager-next/backend/services/rodtep.Service.GetScrip":            true,
	"github.com/janayuv/import-manager-next/backend/services/rodtep.Service.ListAuditLogs":       true,
	"github.com/janayuv/import-manager-next/backend/services/rodtep.Service.ListReconciliations": true,
	"github.com/janayuv/import-manager-next/backend/services/rodtep.Service.ListScrips":          true,

	// Security Service (session auth lifecycle permitted for live copy-DB UI audit; admin/policy/password/TOTP mutations remain blocked)
	"github.com/janayuv/import-manager-next/backend/services/security.Service.Authenticate":               true,
	"github.com/janayuv/import-manager-next/backend/services/security.Service.GetActiveSessions":          true,
	"github.com/janayuv/import-manager-next/backend/services/security.Service.GetAllLockoutStatuses":      true,
	"github.com/janayuv/import-manager-next/backend/services/security.Service.GetAuthSetupStatus":         true,
	"github.com/janayuv/import-manager-next/backend/services/security.Service.GetLockoutStatus":           true,
	"github.com/janayuv/import-manager-next/backend/services/security.Service.GetMyPermissions":           true,
	"github.com/janayuv/import-manager-next/backend/services/security.Service.GetMySession":               true,
	"github.com/janayuv/import-manager-next/backend/services/security.Service.GetRecentAuthEvents":        true,
	"github.com/janayuv/import-manager-next/backend/services/security.Service.GetRolePermissionsMatrix":   true,
	"github.com/janayuv/import-manager-next/backend/services/security.Service.GetSecurityDashboardMetrics": true,
	"github.com/janayuv/import-manager-next/backend/services/security.Service.GetSecuritySettings":        true,
	"github.com/janayuv/import-manager-next/backend/services/security.Service.GetSecurityTrendSeries":     true,
	"github.com/janayuv/import-manager-next/backend/services/security.Service.GetSessionStatus":           true,
	"github.com/janayuv/import-manager-next/backend/services/security.Service.GetTOTPStatus":              true,
	"github.com/janayuv/import-manager-next/backend/services/security.Service.IsRecoveryModeActive":       true,
	"github.com/janayuv/import-manager-next/backend/services/security.Service.ListUserRoles":              true,
	"github.com/janayuv/import-manager-next/backend/services/security.Service.Logout":                     true,
	"github.com/janayuv/import-manager-next/backend/services/security.Service.LogoutWithReason":           true,
	"github.com/janayuv/import-manager-next/backend/services/security.Service.TouchSession":               true,

	// Settings Service
	"github.com/janayuv/import-manager-next/backend/services/settings.Service.GetProfile": true,

	// Shipment Service (CheckReadyForDelivery excluded: mutates shipments.status + writes audit logs!)
	"github.com/janayuv/import-manager-next/backend/services/shipment.Service.CheckDuplicate":            true,
	"github.com/janayuv/import-manager-next/backend/services/shipment.Service.GetByID":                   true,
	"github.com/janayuv/import-manager-next/backend/services/shipment.Service.GetDetail":                 true,
	"github.com/janayuv/import-manager-next/backend/services/shipment.Service.GetTransitShipmentReport":  true,
	"github.com/janayuv/import-manager-next/backend/services/shipment.Service.GetWarehouseDwellReport":   true,
	"github.com/janayuv/import-manager-next/backend/services/shipment.Service.List":                      true,
	"github.com/janayuv/import-manager-next/backend/services/shipment.Service.ListContainers":            true,

	// Shipment Wizard Service
	"github.com/janayuv/import-manager-next/backend/services/shipment_wizard.Service.GetFreezeReadiness":  true,
	"github.com/janayuv/import-manager-next/backend/services/shipment_wizard.Service.GetWizardState":      true,
	"github.com/janayuv/import-manager-next/backend/services/shipment_wizard.Service.ListWizardShipments": true,

	// Supplier Service
	"github.com/janayuv/import-manager-next/backend/services/supplier.Service.CheckDuplicate": true,
	"github.com/janayuv/import-manager-next/backend/services/supplier.Service.GetByID":        true,
	"github.com/janayuv/import-manager-next/backend/services/supplier.Service.GetHistory":     true,
	"github.com/janayuv/import-manager-next/backend/services/supplier.Service.List":           true,

	// Tally ControlService (read-only queries; live Tally HTTP mutations & local DB writes excluded)
	"github.com/janayuv/import-manager-next/backend/services/tally.ControlService.GetCachedMasters":            true,
	"github.com/janayuv/import-manager-next/backend/services/tally.ControlService.GetExpenseMappings":          true,
	"github.com/janayuv/import-manager-next/backend/services/tally.ControlService.GetLatestPrePushAudit":       true,
	"github.com/janayuv/import-manager-next/backend/services/tally.ControlService.GetMappings":                 true,
	"github.com/janayuv/import-manager-next/backend/services/tally.ControlService.GetSettings":                 true,
	"github.com/janayuv/import-manager-next/backend/services/tally.ControlService.IsPushInProgress":            true,
	"github.com/janayuv/import-manager-next/backend/services/tally.ControlService.ListEligibleExpenseInvoices": true,
	"github.com/janayuv/import-manager-next/backend/services/tally.ControlService.ListEligibleShipments":       true,
	"github.com/janayuv/import-manager-next/backend/services/tally.ControlService.ListExpensePushLogs":         true,
	"github.com/janayuv/import-manager-next/backend/services/tally.ControlService.ListMappingSuggestions":      true,
	"github.com/janayuv/import-manager-next/backend/services/tally.ControlService.ListPaymentPushLogs":         true,
	"github.com/janayuv/import-manager-next/backend/services/tally.ControlService.ListPushLogs":                true,
	"github.com/janayuv/import-manager-next/backend/services/tally.ControlService.PreviewExpenseVouchers":      true,
	"github.com/janayuv/import-manager-next/backend/services/tally.ControlService.PreviewPaymentVoucher":       true,
	"github.com/janayuv/import-manager-next/backend/services/tally.ControlService.PreviewShipmentVouchers":     true,
	"github.com/janayuv/import-manager-next/backend/services/tally.ControlService.ScanTallyExpenseMatches":     true,

	// Updater Service (CheckForUpdate excluded: contacts GitHub API)
	"github.com/janayuv/import-manager-next/backend/services/updater.Service.GetCurrentVersion": true,

	// Workflow Service
	"github.com/janayuv/import-manager-next/backend/services/workflow.Service.CompareRuleVersions":         true,
	"github.com/janayuv/import-manager-next/backend/services/workflow.Service.DryRunRuleVersion":           true,
	"github.com/janayuv/import-manager-next/backend/services/workflow.Service.EvaluateRuleRisk":            true,
	"github.com/janayuv/import-manager-next/backend/services/workflow.Service.GetCanaryMonitoring":         true,
	"github.com/janayuv/import-manager-next/backend/services/workflow.Service.GetCostLimits":               true,
	"github.com/janayuv/import-manager-next/backend/services/workflow.Service.GetDeploymentHealthOverview": true,
	"github.com/janayuv/import-manager-next/backend/services/workflow.Service.GetExceptionDetails":         true,
	"github.com/janayuv/import-manager-next/backend/services/workflow.Service.GetIncidentDetails":          true,
	"github.com/janayuv/import-manager-next/backend/services/workflow.Service.GetOperationsOverview":       true,
	"github.com/janayuv/import-manager-next/backend/services/workflow.Service.GetRollbackThresholds":       true,
	"github.com/janayuv/import-manager-next/backend/services/workflow.Service.GetRuleVersion":              true,
	"github.com/janayuv/import-manager-next/backend/services/workflow.Service.ListBackgroundJobs":          true,
	"github.com/janayuv/import-manager-next/backend/services/workflow.Service.ListBugNotes":                true,
	"github.com/janayuv/import-manager-next/backend/services/workflow.Service.ListErrors":                  true,
	"github.com/janayuv/import-manager-next/backend/services/workflow.Service.ListExceptions":              true,
	"github.com/janayuv/import-manager-next/backend/services/workflow.Service.ListIncidents":               true,
	"github.com/janayuv/import-manager-next/backend/services/workflow.Service.ListJobExecutions":           true,
	"github.com/janayuv/import-manager-next/backend/services/workflow.Service.ListOperationalAlerts":       true,
	"github.com/janayuv/import-manager-next/backend/services/workflow.Service.ListRuleVersions":            true,
	"github.com/janayuv/import-manager-next/backend/services/workflow.Service.ListRules":                   true,
}

type readOnlyGuard struct {
	enabled bool
	mu      sync.RWMutex
	idToFQN map[uint32]string
	logger  *logging.Logger
}

func newReadOnlyGuard() *readOnlyGuard {
	return &readOnlyGuard{
		enabled: os.Getenv("IMPORT_MANAGER_READ_ONLY") == "1",
		idToFQN: make(map[uint32]string),
	}
}

func fnv32a(s string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return h.Sum32()
}

func (g *readOnlyGuard) RegisterServices(services []application.Service, logger *logging.Logger) {
	if !g.enabled {
		return
	}
	idMap := make(map[uint32]string)
	knownFQNs := make(map[string]bool)

	for _, svc := range services {
		inst := svc.Instance()
		if inst == nil {
			continue
		}
		ptrType := reflect.TypeOf(inst)
		if ptrType.Kind() != reflect.Ptr {
			continue
		}
		elemType := ptrType.Elem()
		pkgPath := elemType.PkgPath()
		if pkgPath == "github.com/janayuv/import-manager-next" {
			pkgPath = "main"
		}
		typeName := elemType.Name()
		for i := range ptrType.NumMethod() {
			m := ptrType.Method(i)
			if internalWailsMethods[m.Name] {
				continue
			}
			fqn := fmt.Sprintf("%s.%s.%s", pkgPath, typeName, m.Name)
			id := fnv32a(fqn)
			idMap[id] = fqn
			knownFQNs[fqn] = true
		}
	}

	var missing []string
	for fqn := range readOnlyAllowedMethods {
		if !knownFQNs[fqn] {
			missing = append(missing, fqn)
		}
	}
	sort.Strings(missing)

	g.mu.Lock()
	g.idToFQN = idMap
	g.logger = logger
	g.mu.Unlock()

	if logger != nil {
		logger.Info("read-only guard enabled (allow-list mode)",
			"allowedMethods", len(readOnlyAllowedMethods),
			"totalBoundMethods", len(knownFQNs),
			"unknownAllowlistEntries", len(missing),
		)
		if len(missing) > 0 {
			logger.Warn("read-only guard allow-list contains unrecognized methods", "methods", missing)
		}
	}
}

type wailsRuntimeEnvelope struct {
	Object *int            `json:"object"`
	Method *int            `json:"method"`
	Args   json.RawMessage `json:"args"`
}

type wailsCallArgs struct {
	MethodName string `json:"methodName"`
	MethodID   uint32 `json:"methodID"`
}

func (g *readOnlyGuard) resolveFQN(methodID uint32, methodName string) string {
	if methodName != "" {
		return methodName
	}
	g.mu.RLock()
	fqn := g.idToFQN[methodID]
	g.mu.RUnlock()
	return fqn
}

func (g *readOnlyGuard) isCallAllowed(bodyBytes []byte) (allowed bool, fqn string, methodID uint32, methodName string) {
	var env wailsRuntimeEnvelope
	if err := json.Unmarshal(bodyBytes, &env); err != nil {
		return false, "", 0, ""
	}
	if env.Object == nil || *env.Object != wailsCallObjectID {
		return true, "", 0, ""
	}
	var call wailsCallArgs
	if len(env.Args) > 0 {
		if err := json.Unmarshal(env.Args, &call); err != nil {
			return false, "", 0, ""
		}
	}
	fqn = g.resolveFQN(call.MethodID, call.MethodName)
	if fqn == "" {
		return false, "", call.MethodID, call.MethodName
	}
	return readOnlyAllowedMethods[fqn], fqn, call.MethodID, call.MethodName
}

func (g *readOnlyGuard) logBlocked(reason, fqn string, methodID uint32, methodName string) {
	g.mu.RLock()
	l := g.logger
	g.mu.RUnlock()
	if l != nil {
		l.Warn("read-only guard blocked runtime call",
			"reason", reason,
			"fqn", fqn,
			"methodID", methodID,
			"methodName", methodName,
		)
		return
	}
	log.Printf("READ_ONLY_GUARD blocked reason=%s fqn=%q methodID=%d methodName=%q", reason, fqn, methodID, methodName)
}

func writeBlockedCallError(rw http.ResponseWriter, msg string) {
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(http.StatusUnprocessableEntity)
	_ = json.NewEncoder(rw).Encode(map[string]any{
		"kind":    "RuntimeError",
		"message": msg,
	})
}

func (g *readOnlyGuard) Middleware() application.Middleware {
	if !g.enabled {
		return nil
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
			if req.URL.Path == "/wails/runtime" {
				if req.Header.Get("x-wails-chunk-id") != "" {
					g.logBlocked("chunked_request_blocked", "", 0, "")
					writeBlockedCallError(rw, "READ_ONLY_GUARD: chunked runtime calls are blocked in read-only mode")
					return
				}
				const maxInspectBytes = 4 << 20
				req.Body = http.MaxBytesReader(rw, req.Body, maxInspectBytes)
				bodyBytes, err := io.ReadAll(req.Body)
				if err != nil {
					g.logBlocked("unreadable_body", "", 0, "")
					writeBlockedCallError(rw, "READ_ONLY_GUARD: failed to inspect runtime call body")
					return
				}
				req.Body = io.NopCloser(bytes.NewReader(bodyBytes))

				if len(bodyBytes) == 0 && req.URL.Query().Get("object") == "0" {
					g.logBlocked("query_call_blocked", "", 0, "")
					writeBlockedCallError(rw, "READ_ONLY_GUARD: query-encoded runtime calls are blocked in read-only mode")
					return
				}

				if len(bodyBytes) > 0 {
					allowed, fqn, methodID, methodName := g.isCallAllowed(bodyBytes)
					if !allowed {
						g.logBlocked("not_in_allowlist", fqn, methodID, methodName)
						label := fqn
						if label == "" {
							label = fmt.Sprintf("methodID=%d", methodID)
						}
						writeBlockedCallError(rw, fmt.Sprintf("READ_ONLY_GUARD: method %s is blocked in read-only mode", label))
						return
					}
				}
			}
			next.ServeHTTP(rw, req)
		})
	}
}
