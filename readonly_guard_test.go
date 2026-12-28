//go:build !production

package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/janayuv/import-manager-next/backend/app/bootstrap"
	"github.com/janayuv/import-manager-next/backend/app/lifecycle"
	"github.com/janayuv/import-manager-next/backend/services/ai_copilot"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/mobile_sync"
	"github.com/janayuv/import-manager-next/backend/services/tally"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestReadOnlyGuardAllowListAndBlocking(t *testing.T) {
	t.Setenv("IMPORT_MANAGER_DB_KEY", "ro-guard-test-key-0123456789abcdef01")
	t.Setenv("IMPORT_MANAGER_DISABLE_SCHEDULER", "1")
	t.Setenv("IMPORT_MANAGER_READ_ONLY", "1")
	dataDir := filepath.Join(t.TempDir(), "appdata")

	rt, err := bootstrap.Initialize(nil, dataDir)
	if err != nil {
		t.Fatalf("bootstrap.Initialize failed: %v", err)
	}
	coord := lifecycle.NewCoordinator(rt)
	defer coord.Close()

	guard := newReadOnlyGuard()
	if !guard.enabled {
		t.Fatalf("expected readOnlyGuard.enabled=true")
	}

	appService := NewAppService(rt)
	services := []application.Service{
		application.NewService(appService),
		application.NewService(rt.Memory),
		application.NewService(rt.Security),
		application.NewService(audit.NewQueryService(rt.Audit)),
		application.NewService(rt.Options),
		application.NewService(rt.Suppliers),
		application.NewService(rt.Items),
		application.NewService(rt.Shipments),
		application.NewService(rt.ShipmentWizard),
		application.NewService(rt.Invoices),
		application.NewService(rt.InvoiceWizard),
		application.NewService(rt.PaymentPO),
		application.NewService(rt.BOE),
		application.NewService(rt.BOEEntry),
		application.NewService(rt.BOESummary),
		application.NewService(rt.CBICRates),
		application.NewService(rt.Insurance),
		application.NewService(rt.Expenses),
		application.NewService(rt.ExpenseReports),
		application.NewService(rt.Reports),
		application.NewService(rt.RoDTEP),
		application.NewService(rt.CEPA),
		application.NewService(rt.Dashboard),
		application.NewService(rt.Settings),
		application.NewService(rt.AI),
		application.NewService(ai_copilot.NewControlService(rt.Copilot)),
		application.NewService(rt.GmailAgent),
		application.NewService(rt.Backup),
		application.NewService(rt.GoogleDrive),
		application.NewService(rt.RecycleBin),
		application.NewService(rt.DatabaseManagement),
		application.NewService(rt.Workflow),
		application.NewService(rt.Updater),
		application.NewService(rt.Company),
		application.NewService(tally.NewControlService(rt.Tally)),
		application.NewService(mobile_sync.NewControlService(rt.MobileSync)),
		application.NewService(rt.HealthService),
	}
	guard.RegisterServices(services, rt.Logger)

	// Exhaustive classification check for every exported method on *tally.ControlService.
	const tallyPkgPrefix = "github.com/janayuv/import-manager-next/backend/services/tally.ControlService."
	tallyReadOnlyBlockedMethods := map[string]bool{
		tallyPkgPrefix + "TestConnection":              true,
		tallyPkgPrefix + "SyncFromTally":               true,
		tallyPkgPrefix + "RunSafetyCheck":              true,
		tallyPkgPrefix + "SaveSettings":                true,
		tallyPkgPrefix + "SaveMappings":                true,
		tallyPkgPrefix + "ExportVoucherXML":            true,
		tallyPkgPrefix + "PushVoucher":                 true,
		tallyPkgPrefix + "PushBothVouchers":            true,
		tallyPkgPrefix + "VerifyPushStatus":            true,
		tallyPkgPrefix + "ResetPushLock":               true,
		tallyPkgPrefix + "MarkManualEntryDone":         true,
		tallyPkgPrefix + "UndoManualEntryDone":         true,
		tallyPkgPrefix + "SaveExpenseMappings":         true,
		tallyPkgPrefix + "RunExpenseSafetyCheck":       true,
		tallyPkgPrefix + "ExportExpenseVoucherXML":     true,
		tallyPkgPrefix + "PushExpenseVoucher":          true,
		tallyPkgPrefix + "PushBothExpenseVouchers":     true,
		tallyPkgPrefix + "VerifyExpensePushStatus":     true,
		tallyPkgPrefix + "ResetExpensePushLock":        true,
		tallyPkgPrefix + "MarkExpenseManualDone":       true,
		tallyPkgPrefix + "BulkMarkExpenseManualDone":   true,
		tallyPkgPrefix + "UndoExpenseManualDone":       true,
		tallyPkgPrefix + "SuggestUnmappedMappings":     true,
		tallyPkgPrefix + "ApplyMappingSuggestions":     true,
		tallyPkgPrefix + "RejectMappingSuggestions":    true,
		tallyPkgPrefix + "RunPrePushAudit":             true,
		tallyPkgPrefix + "AcknowledgeAuditFinding":     true,
		tallyPkgPrefix + "DiagnoseLogError":            true,
		tallyPkgPrefix + "ExportPaymentVoucherXML":     true,
		tallyPkgPrefix + "PushPaymentVoucher":          true,
	}
	tallyType := reflect.TypeOf(tally.NewControlService(rt.Tally))
	if tallyType == nil {
		t.Fatalf("expected tally.ControlService type to be non-nil")
	}
	for i := range tallyType.NumMethod() {
		m := tallyType.Method(i)
		if internalWailsMethods[m.Name] {
			continue
		}
		fqn := tallyPkgPrefix + m.Name
		allowed := readOnlyAllowedMethods[fqn]
		blocked := tallyReadOnlyBlockedMethods[fqn]
		if allowed && blocked {
			t.Fatalf("tally.ControlService.%s cannot be in both allow and block lists", m.Name)
		}
		if !allowed && !blocked {
			t.Fatalf("tally.ControlService.%s is not classified in readOnlyAllowedMethods or tallyReadOnlyBlockedMethods", m.Name)
		}
	}
	for fqn := range tallyReadOnlyBlockedMethods {
		methodName := strings.TrimPrefix(fqn, tallyPkgPrefix)
		if _, ok := tallyType.MethodByName(methodName); !ok {
			t.Fatalf("tallyReadOnlyBlockedMethods contains unknown method: %s", fqn)
		}
	}
	for _, internalMethod := range []string{"SetDB", "BeginDBSwitch", "RecoverInterruptedPushes", "SetClientOptions"} {
		if _, ok := tallyType.MethodByName(internalMethod); ok {
			t.Fatalf("tally.ControlService must not expose internal lifecycle method %s", internalMethod)
		}
	}

	// Verify every allow-list entry resolves to a real registered bound method.
	knownFQNs := make(map[string]bool, len(guard.idToFQN))
	for _, fqn := range guard.idToFQN {
		knownFQNs[fqn] = true
	}
	for _, internalMethod := range []string{"SetDB", "BeginDBSwitch", "RecoverInterruptedPushes", "SetClientOptions"} {
		if knownFQNs[tallyPkgPrefix+internalMethod] ||
			knownFQNs["github.com/janayuv/import-manager-next/backend/services/tally.Service."+internalMethod] {
			t.Fatalf("internal tally lifecycle method %s must not be bound to Wails RPC", internalMethod)
		}
	}
	for fqn := range readOnlyAllowedMethods {
		if !knownFQNs[fqn] {
			t.Fatalf("allow-list contains unknown FQN: %s", fqn)
		}
	}

	nextCalled := 0
	mw := guard.Middleware()
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled++
		w.WriteHeader(http.StatusOK)
	}))

	sendCall := func(payload any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/wails/runtime", bytes.NewReader(raw))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// 1. Allow-listed method by ID (AppService.GetBootstrapInfo = 2420869800)
	rec := sendCall(map[string]any{
		"object": 0,
		"method": 0,
		"args": map[string]any{
			"call-id":  "c1",
			"methodID": 2420869800,
		},
	})
	if rec.Code != http.StatusOK || nextCalled != 1 {
		t.Fatalf("expected GetBootstrapInfo by ID to pass, got code=%d nextCalled=%d body=%s", rec.Code, nextCalled, rec.Body.String())
	}

	// 2. Allow-listed method by Name (main.AppService.GetSystemHealthSummary — as used in health-service.ts)
	rec = sendCall(map[string]any{
		"object": 0,
		"method": 0,
		"args": map[string]any{
			"call-id":    "c2",
			"methodName": "main.AppService.GetSystemHealthSummary",
		},
	})
	if rec.Code != http.StatusOK || nextCalled != 2 {
		t.Fatalf("expected GetSystemHealthSummary by Name to pass, got code=%d nextCalled=%d", rec.Code, nextCalled)
	}

	// 3. Non-Call runtime object (Window = 6) passes through
	rec = sendCall(map[string]any{
		"object": 6,
		"method": 0,
		"args":   map[string]any{},
	})
	if rec.Code != http.StatusOK || nextCalled != 3 {
		t.Fatalf("expected non-Call runtime object to pass, got code=%d nextCalled=%d", rec.Code, nextCalled)
	}

	// 3b. Session lifecycle auth methods (Authenticate, TouchSession, Logout, LogoutWithReason) are permitted
	for idx, fqn := range []string{
		"github.com/janayuv/import-manager-next/backend/services/security.Service.Authenticate",
		"github.com/janayuv/import-manager-next/backend/services/security.Service.TouchSession",
		"github.com/janayuv/import-manager-next/backend/services/security.Service.Logout",
		"github.com/janayuv/import-manager-next/backend/services/security.Service.LogoutWithReason",
	} {
		rec = sendCall(map[string]any{
			"object": 0,
			"method": 0,
			"args": map[string]any{
				"call-id":  "auth-" + fqn,
				"methodID": fnv32a(fqn),
			},
		})
		if rec.Code != http.StatusOK || nextCalled != 4+idx {
			t.Fatalf("expected %s to pass, got code=%d nextCalled=%d body=%s", fqn, rec.Code, nextCalled, rec.Body.String())
		}
	}

	// 3c. Allow-listed read-only Tally methods are permitted
	tallyAllowed := []string{
		"ListEligibleShipments",
		"PreviewShipmentVouchers",
		"GetSettings",
		"GetMappings",
		"GetCachedMasters",
		"ListPushLogs",
		"IsPushInProgress",
		"GetExpenseMappings",
		"ListEligibleExpenseInvoices",
		"PreviewExpenseVouchers",
		"ListExpensePushLogs",
		"ScanTallyExpenseMatches",
	}
	for idx, method := range tallyAllowed {
		fqn := tallyPkgPrefix + method
		rec = sendCall(map[string]any{
			"object": 0,
			"method": 0,
			"args": map[string]any{
				"call-id":  "tally-ok-" + method,
				"methodID": fnv32a(fqn),
			},
		})
		if rec.Code != http.StatusOK || nextCalled != 8+idx {
			t.Fatalf("expected %s to pass, got code=%d nextCalled=%d body=%s", fqn, rec.Code, nextCalled, rec.Body.String())
		}
	}

	// 4. Dangerous read-sounding and mutating methods MUST be blocked!
	blockedCases := []struct {
		name string
		id   uint32
	}{
		{"shipment.CheckReadyForDelivery", fnv32a("github.com/janayuv/import-manager-next/backend/services/shipment.Service.CheckReadyForDelivery")},
		{"google_drive.ListBackups", fnv32a("github.com/janayuv/import-manager-next/backend/services/google_drive.Service.ListBackups")},
		{"ai.ListFreeModels", fnv32a("github.com/janayuv/import-manager-next/backend/services/ai.Service.ListFreeModels")},
		{"ai.ListProviderModels", fnv32a("github.com/janayuv/import-manager-next/backend/services/ai.Service.ListProviderModels")},
		{"appservice.CheckForUpdate", fnv32a("main.AppService.CheckForUpdate")},
		{"updater.CheckForUpdate", fnv32a("github.com/janayuv/import-manager-next/backend/services/updater.Service.CheckForUpdate")},
		{"boe_entry.ParseBOEDocument", fnv32a("github.com/janayuv/import-manager-next/backend/services/boe_entry.Service.ParseBOEDocument")},
		{"security.VerifyCredentials", fnv32a("github.com/janayuv/import-manager-next/backend/services/security.Service.VerifyCredentials")},
		{"security.ChangePassword", fnv32a("github.com/janayuv/import-manager-next/backend/services/security.Service.ChangePassword")},
		{"supplier.Create", fnv32a("github.com/janayuv/import-manager-next/backend/services/supplier.Service.Create")},
		{"backup.RunScheduleNow", fnv32a("github.com/janayuv/import-manager-next/backend/services/backup.Service.RunScheduleNow")},
		{"tally.PushVoucher", fnv32a(tallyPkgPrefix + "PushVoucher")},
		{"tally.PushBothVouchers", fnv32a(tallyPkgPrefix + "PushBothVouchers")},
		{"tally.RunSafetyCheck", fnv32a(tallyPkgPrefix + "RunSafetyCheck")},
		{"tally.TestConnection", fnv32a(tallyPkgPrefix + "TestConnection")},
		{"tally.VerifyPushStatus", fnv32a(tallyPkgPrefix + "VerifyPushStatus")},
		{"tally.SyncFromTally", fnv32a(tallyPkgPrefix + "SyncFromTally")},
		{"tally.ExportVoucherXML", fnv32a(tallyPkgPrefix + "ExportVoucherXML")},
		{"tally.ResetPushLock", fnv32a(tallyPkgPrefix + "ResetPushLock")},
		{"tally.SaveSettings", fnv32a(tallyPkgPrefix + "SaveSettings")},
		{"tally.SaveMappings", fnv32a(tallyPkgPrefix + "SaveMappings")},
		{"tally.MarkManualEntryDone", fnv32a(tallyPkgPrefix + "MarkManualEntryDone")},
		{"tally.UndoManualEntryDone", fnv32a(tallyPkgPrefix + "UndoManualEntryDone")},
		{"tally.SaveExpenseMappings", fnv32a(tallyPkgPrefix + "SaveExpenseMappings")},
		{"tally.RunExpenseSafetyCheck", fnv32a(tallyPkgPrefix + "RunExpenseSafetyCheck")},
		{"tally.ExportExpenseVoucherXML", fnv32a(tallyPkgPrefix + "ExportExpenseVoucherXML")},
		{"tally.PushExpenseVoucher", fnv32a(tallyPkgPrefix + "PushExpenseVoucher")},
		{"tally.PushBothExpenseVouchers", fnv32a(tallyPkgPrefix + "PushBothExpenseVouchers")},
		{"tally.VerifyExpensePushStatus", fnv32a(tallyPkgPrefix + "VerifyExpensePushStatus")},
		{"tally.ResetExpensePushLock", fnv32a(tallyPkgPrefix + "ResetExpensePushLock")},
		{"tally.MarkExpenseManualDone", fnv32a(tallyPkgPrefix + "MarkExpenseManualDone")},
		{"tally.BulkMarkExpenseManualDone", fnv32a(tallyPkgPrefix + "BulkMarkExpenseManualDone")},
		{"tally.UndoExpenseManualDone", fnv32a(tallyPkgPrefix + "UndoExpenseManualDone")},
	}
	for _, tc := range blockedCases {
		rec := sendCall(map[string]any{
			"object": 0,
			"method": 0,
			"args": map[string]any{
				"call-id":  "blk-" + tc.name,
				"methodID": tc.id,
			},
		})
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: expected HTTP 422 blocked, got %d", tc.name, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "READ_ONLY_GUARD") {
			t.Fatalf("%s: expected READ_ONLY_GUARD message, got %s", tc.name, rec.Body.String())
		}
	}
	if nextCalled != 7+len(tallyAllowed) {
		t.Fatalf("expected no blocked calls to reach next handler, got nextCalled=%d", nextCalled)
	}

	// Confirm blocked calls were logged to import-manager.log in the isolated dataDir.
	logBytes, err := os.ReadFile(rt.Logger.Path())
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	logStr := string(logBytes)
	expectedDBEscaped := strings.ReplaceAll(filepath.Join(dataDir, "import_manager.db"), `\`, `\\`)
	if !strings.Contains(logStr, "read-only guard blocked runtime call") ||
		!strings.Contains(logStr, "CheckReadyForDelivery") ||
		!strings.Contains(logStr, expectedDBEscaped) {
		t.Fatalf("expected blocked call and databasePath (%s) in log, got:\n%s", expectedDBEscaped, logStr)
	}
}
