package tally_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/boe"
	"github.com/janayuv/import-manager-next/backend/services/boe_entry"
	"github.com/janayuv/import-manager-next/backend/services/invoice_wizard"
	"github.com/janayuv/import-manager-next/backend/services/item_master"
	"github.com/janayuv/import-manager-next/backend/services/security"
	"github.com/janayuv/import-manager-next/backend/services/shipment"
	"github.com/janayuv/import-manager-next/backend/services/supplier"
	"github.com/janayuv/import-manager-next/backend/services/tally"
)

type testEnv struct {
	t        *testing.T
	db       *sql.DB
	mgr      *connection.Manager
	audit    *audit.Service
	sec      *security.Service
	boeEntry *boe_entry.Service
	svc      *tally.Service

	supplierID string
	shipmentID string
	boeID      string
	boeCalcID  string
}

func setupTestEnv(t *testing.T, companyID string) *testEnv {
	t.Helper()
	tmp := t.TempDir()
	mgr, err := connection.OpenEncrypted(filepath.Join(tmp, "tally_test.db"), "test-key-32-chars-minimum-123456")
	if err != nil {
		t.Fatalf("open encrypted db: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })

	db := mgr.DB()
	if _, err := migrations.Run(context.Background(), db, "1.0.0", nil); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	auditSvc := audit.NewService(db)
	secSvc := security.NewService(db, false, auditSvc)
	if _, err := secSvc.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("complete admin setup: %v", err)
	}

	supSvc := supplier.NewService(db, secSvc, auditSvc)
	sup, err := supSvc.Create(models.SupplierInput{
		SupplierName: "Seoul Steel Co., Ltd.",
		ShortName:    "SEOUL STEEL",
		Country:      "Korea",
		Email:        "sales@seoulsteel.test",
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}

	itemSvc := item_master.NewService(db, secSvc, auditSvc, tmp)
	item, err := itemSvc.Create(models.ItemInput{
		PartNumber:      "SS-001",
		ItemDescription: "Cold Rolled Steel Coil",
		Unit:            "KGS",
		Currency:        "KRW",
		UnitPrice:       1000,
		HSNCode:         "72091600",
		SupplierID:      sup.ID,
		IsActive:        true,
		BCD:             "7.5",
		SWS:             "10",
		IGST:            "18",
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}

	boeSvc := boe.NewService(db, secSvc, auditSvc, tmp)
	boeEntrySvc := boe_entry.NewService(db, secSvc, auditSvc)

	calcItem := models.BOECalculationItemInput{
		ItemID:            item.ID,
		PartNumber:        item.PartNumber,
		Description:       item.ItemDescription,
		HSNCode:           item.HSNCode,
		Unit:              item.Unit,
		Quantity:          20791.296,
		UnitPrice:         1000,
		ActualBCDRate:     7.5,
		ActualSWSRate:     10,
		ActualIGSTRate:    18,
		CalculationMethod: "Standard",
		BOEBCDRate:        7.5,
		BOESWSRate:        10,
		BOEIGSTRate:       18,
	}
	previewCalc, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm:      "CIF",
		ExchangeRate:  0.0725,
		InsuranceMode: "included",
		LineItems:     []models.BOECalculationItemInput{calcItem},
	})
	if err != nil {
		t.Fatalf("CalculateDuties: %v", err)
	}
	dutyRounded := math.Round(previewCalc.CustomsDutyTotal)

	be, err := boeSvc.Create(models.BOEDetailInput{
		BENumber:             "4808561",
		BEDate:               "2026-11-03",
		Location:             "INMAA4",
		TotalAssessmentValue: 1507369,
		DutyAmount:           dutyRounded,
		PaymentDate:          "2026-11-04",
		DutyPaid:             dutyRounded,
		ChallanNumber:        "CH-4808561",
		BOEStage:             "FINAL_COPY",
	})
	if err != nil {
		t.Fatalf("create BOE: %v", err)
	}

	shipSvc := shipment.NewService(db, secSvc, auditSvc)
	sh, err := shipSvc.Create(models.ShipmentInput{
		SupplierID:          sup.ID,
		InvoiceNumber:       "CNF-2610-03",
		InvoiceDate:         "2026-10-08",
		GoodsCategory:       "Raw Material",
		InvoiceValue:        20791296,
		InvoiceCurrency:     "KRW",
		Incoterm:            "CIF",
		FactoryDeliveryDate: "2026-12-16",
		BOEID:               be.ID,
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}

	invWizSvc := invoice_wizard.NewService(db, secSvc, auditSvc)
	if _, err := invWizSvc.SaveInvoice(models.SaveInvoiceRequest{
		ShipmentID:           sh.ID,
		Finalize:             true,
		LineTotalDecimals:    0,
		InvoiceTotalDecimals: 0,
		Lines: []models.InvoiceLineInput{
			{
				ItemID:      item.ID,
				Quantity:    20791.296,
				UnitPrice:   1000,
				DutyPercent: 7.5,
				SWSPercent:  10,
				IGSTPercent: 18,
			},
		},
	}); err != nil {
		t.Fatalf("save invoice: %v", err)
	}

	calcParams := models.BOECalcParams{
		ShipmentID:      sh.ID,
		BOEID:           be.ID,
		SupplierName:    sup.SupplierName,
		InvoiceNumber:   sh.InvoiceNumber,
		InvoiceCurrency: "KRW",
		Incoterm:        "CIF",
		Status:          "Reconciled",
		ExchangeRate:    0.0725,
		InsuranceMode:   "included",
		LineItems:       []models.BOECalculationItemInput{calcItem},
	}
	savedCalc, err := boeEntrySvc.SaveCalculation(calcParams)
	if err != nil {
		t.Fatalf("save calculation: %v", err)
	}

	tallySvc := tally.NewService(db, boeEntrySvc, secSvc, auditSvc, func() string { return companyID })

	return &testEnv{
		t:          t,
		db:         db,
		mgr:        mgr,
		audit:      auditSvc,
		sec:        secSvc,
		boeEntry:   boeEntrySvc,
		svc:        tallySvc,
		supplierID: sup.ID,
		shipmentID: sh.ID,
		boeID:      be.ID,
		boeCalcID:  savedCalc.ID,
	}
}

func (e *testEnv) configureDefaultSettingsAndMappings(serverURL string, livePush bool) {
	e.t.Helper()
	_, err := e.svc.SaveSettings(models.TallySettingsInput{
		ServerURL:              serverURL,
		TallyCompanyName:       "Test Import Company",
		TallyCompanyGUID:       "guid-abc-123",
		TallyLockDate:          "2026-03-31",
		InvoiceVoucherType:     "Purchase",
		BOEVoucherType:         "Import Purchases",
		DefaultPurchaseLedger:  "Raw Materials - Imported",
		IGSTLedger:             "IGST Receivable (IMPORT)",
		CustomsDutyLedger:      "Customs Duty Paid(Raw Matl)",
		CustomsAdvanceLedger:   "Customs Duty Advance",
		BOERefPrefix:           "",
		InvoiceSupplierRefType: "New Ref",
		BOEAdvanceRefType:      "New Ref",
		ReadTimeoutSec:         2,
		WriteTimeoutSec:        2,
		LivePushEnabled:           livePush,
		RequireDeliveryForPush:    true,
		LiveDuplicateCheckEnabled: true,
		AIFirewallEnabled:         true,
	})
	if err != nil {
		e.t.Fatalf("SaveSettings: %v", err)
	}
	_, err = e.svc.SaveMappings(models.TallyMappingsInput{
		SupplierMappings: []models.TallySupplierMappingInput{
			{SupplierID: e.supplierID, TallyLedgerName: "Seoul Steel Co., Ltd."},
		},
		CategoryMappings: []models.TallyCategoryMappingInput{
			{GoodsCategory: "Raw Material", TallyPurchaseLedger: "Raw Materials - Imported"},
		},
	})
	if err != nil {
		e.t.Fatalf("SaveMappings: %v", err)
	}
}

type mockTallyConfig struct {
	mu                sync.Mutex
	companiesXML      string
	ledgersXML        string
	voucherTypesXML   string
	pendingBillsXML   string
	existingVouchers  string
	importResponseXML string
	importResponseFn  func(body string) string
	importDelay       time.Duration
	importStartedCh   chan struct{}
	importReleaseCh   chan struct{}
	importCalls       int
	findExistingCalls int
}

func newDefaultMockTally() *mockTallyConfig {
	return &mockTallyConfig{
		companiesXML: `<ENVELOPE><BODY><DATA><COLLECTION>
			<COMPANY NAME="Test Import Company">
				<NAME>Test Import Company</NAME>
				<GUID>guid-abc-123</GUID>
				<BOOKSFROM>20260401</BOOKSFROM>
				<STARTINGFROM>20260401</STARTINGFROM>
				<ENDINGAT>20270331</ENDINGAT>
				<COMPANYNUMBER>10001</COMPANYNUMBER>
			</COMPANY>
		</COLLECTION></DATA></BODY></ENVELOPE>`,
		ledgersXML: `<ENVELOPE><BODY><DATA><COLLECTION>
			<LEDGER NAME="Seoul Steel Co., Ltd."><NAME>Seoul Steel Co., Ltd.</NAME><PARENT>Sundry Creditors</PARENT><ISBILLWISEON>Yes</ISBILLWISEON></LEDGER>
			<LEDGER NAME="Raw Materials - Imported"><NAME>Raw Materials - Imported</NAME><PARENT>Purchase Accounts</PARENT><ISBILLWISEON>No</ISBILLWISEON></LEDGER>
			<LEDGER NAME="IGST Receivable (IMPORT)"><NAME>IGST Receivable (IMPORT)</NAME><PARENT>Duties &amp; Taxes</PARENT><ISBILLWISEON>No</ISBILLWISEON></LEDGER>
			<LEDGER NAME="Customs Duty Paid(Raw Matl)"><NAME>Customs Duty Paid(Raw Matl)</NAME><PARENT>Direct Expenses</PARENT><ISBILLWISEON>No</ISBILLWISEON></LEDGER>
			<LEDGER NAME="Customs Duty Advance"><NAME>Customs Duty Advance</NAME><PARENT>Current Assets</PARENT><ISBILLWISEON>Yes</ISBILLWISEON></LEDGER>
		</COLLECTION></DATA></BODY></ENVELOPE>`,
		voucherTypesXML: `<ENVELOPE><BODY><DATA><COLLECTION>
			<VOUCHERTYPE NAME="Purchase"><NAME>Purchase</NAME><PARENT>Purchase</PARENT><NUMBERINGMETHOD>Automatic</NUMBERINGMETHOD></VOUCHERTYPE>
			<VOUCHERTYPE NAME="Import Purchases"><NAME>Import Purchases</NAME><PARENT>Purchase</PARENT><NUMBERINGMETHOD>Automatic</NUMBERINGMETHOD></VOUCHERTYPE>
		</COLLECTION></DATA></BODY></ENVELOPE>`,
		pendingBillsXML:   `<ENVELOPE><BODY><DATA><COLLECTION></COLLECTION></DATA></BODY></ENVELOPE>`,
		existingVouchers:  `<ENVELOPE><BODY><DATA><COLLECTION></COLLECTION></DATA></BODY></ENVELOPE>`,
		importResponseXML: `<RESPONSE><CREATED>1</CREATED><ALTERED>0</ALTERED><ERRORS>0</ERRORS><LASTVCHID>9001</LASTVCHID><VCHNUMBER>PUR/26-27/001</VCHNUMBER></RESPONSE>`,
	}
}

func startMockTallyServer(t *testing.T, cfg *mockTallyConfig) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		body := string(bodyBytes)
		w.Header().Set("Content-Type", "application/xml")

		switch {
		case strings.Contains(body, "ImpMgrLoadedCompanies"):
			cfg.mu.Lock()
			resp := cfg.companiesXML
			cfg.mu.Unlock()
			_, _ = w.Write([]byte(resp))
		case strings.Contains(body, "ImpMgrLedgers"):
			cfg.mu.Lock()
			resp := cfg.ledgersXML
			cfg.mu.Unlock()
			_, _ = w.Write([]byte(resp))
		case strings.Contains(body, "ImpMgrVoucherTypes"):
			cfg.mu.Lock()
			resp := cfg.voucherTypesXML
			cfg.mu.Unlock()
			_, _ = w.Write([]byte(resp))
		case strings.Contains(body, "ImpMgrPendingBills"):
			cfg.mu.Lock()
			resp := cfg.pendingBillsXML
			cfg.mu.Unlock()
			_, _ = w.Write([]byte(resp))
		case strings.Contains(body, "ImpMgrExistingVouchers"):
			cfg.mu.Lock()
			cfg.findExistingCalls++
			resp := cfg.existingVouchers
			cfg.mu.Unlock()
			_, _ = w.Write([]byte(resp))
		case strings.Contains(body, "Import Data"):
			cfg.mu.Lock()
			cfg.importCalls++
			delay := cfg.importDelay
			started := cfg.importStartedCh
			release := cfg.importReleaseCh
			fn := cfg.importResponseFn
			resp := cfg.importResponseXML
			cfg.mu.Unlock()

			if started != nil {
				close(started)
			}
			if release != nil {
				<-release
			}
			if delay > 0 {
				time.Sleep(delay)
			}
			if fn != nil {
				resp = fn(body)
			}
			_, _ = w.Write([]byte(resp))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (e *testEnv) defaultPushReq(kind string) models.TallyPushRequest {
	previews, err := e.svc.PreviewShipmentVouchers(e.shipmentID)
	if err != nil {
		e.t.Fatalf("PreviewShipmentVouchers: %v", err)
	}
	var p *models.TallyVoucherPreview
	if kind == tally.EntryKindInvoice {
		p = previews.Invoice
	} else {
		p = previews.BOE
	}
	if p == nil {
		e.t.Fatalf("expected non-nil %s preview (invErr=%s, boeErr=%s)", kind, previews.InvoiceError, previews.BOEError)
	}
	return models.TallyPushRequest{
		ShipmentID:   e.shipmentID,
		EntryKind:    kind,
		VoucherDate:  p.VoucherDate,
		PrimaryRefNo: p.PrimaryRefNo,
		BOERefNo:     p.BOERefNo,
		Narration:    p.Narration,
	}
}

func TestPushVoucher_LivePushDisabledBlock(t *testing.T) {
	env := setupTestEnv(t, "COMP-1")
	mockCfg := newDefaultMockTally()
	srv := startMockTallyServer(t, mockCfg)

	// Phase 1a: live_push_enabled = false
	env.configureDefaultSettingsAndMappings(srv.URL, false)

	res, err := env.svc.PushVoucher(env.defaultPushReq(tally.EntryKindInvoice))
	if err == nil {
		t.Fatalf("expected PushVoucher to block when live_push_enabled == 0, got res=%+v", res)
	}
	if res.SafetyReport.LivePushEnabled || res.SafetyReport.CanPush {
		t.Fatalf("expected LivePushEnabled=false and CanPush=false, got %+v", res.SafetyReport)
	}
	if mockCfg.importCalls != 0 {
		t.Fatalf("expected 0 Import Data HTTP calls when live push disabled, got %d", mockCfg.importCalls)
	}

	// Non-Admin (Manager role) calling SaveSettings with LivePushEnabled = true must be rejected
	env.sec.Logout()
	if _, err := env.db.Exec(`UPDATE user_roles SET role = 'manager' WHERE user_id = 'admin'`); err != nil {
		t.Fatalf("downgrade role to manager: %v", err)
	}
	if _, err := env.sec.Authenticate("admin", "StrongPass1!", false); err != nil {
		t.Fatalf("re-authenticate as manager: %v", err)
	}

	if _, err := env.svc.SaveSettings(models.TallySettingsInput{
		ServerURL:              srv.URL,
		TallyCompanyName:       "Test Import Company",
		TallyCompanyGUID:       "guid-abc-123",
		TallyLockDate:          "2026-03-31",
		InvoiceVoucherType:     "Purchase",
		BOEVoucherType:         "Import Purchases",
		DefaultPurchaseLedger:  "Raw Materials - Imported",
		IGSTLedger:             "IGST Receivable (IMPORT)",
		CustomsDutyLedger:      "Customs Duty Paid(Raw Matl)",
		CustomsAdvanceLedger:   "Customs Duty Advance",
		InvoiceSupplierRefType: "New Ref",
		BOEAdvanceRefType:      "New Ref",
		ReadTimeoutSec:         2,
		WriteTimeoutSec:           2,
		LivePushEnabled:           true,
		LiveDuplicateCheckEnabled: true,
		AIFirewallEnabled:         true,
	}); err == nil {
		t.Fatalf("expected non-Administrator Manager to be rejected when toggling LivePushEnabled=true")
	}
}

func TestPushVoucher_CompanyGUIDLockAndBooksPeriod(t *testing.T) {
	env := setupTestEnv(t, "COMP-1")
	mockCfg := newDefaultMockTally()
	srv := startMockTallyServer(t, mockCfg)
	env.configureDefaultSettingsAndMappings(srv.URL, true)

	// 1. GUID mismatch
	mockCfg.mu.Lock()
	mockCfg.companiesXML = `<ENVELOPE><BODY><DATA><COLLECTION>
		<COMPANY NAME="Other Company"><NAME>Other Company</NAME><GUID>wrong-guid-999</GUID><BOOKSFROM>20260401</BOOKSFROM><STARTINGFROM>20260401</STARTINGFROM><ENDINGAT>20270331</ENDINGAT></COMPANY>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	if _, err := env.svc.PushVoucher(env.defaultPushReq(tally.EntryKindInvoice)); err == nil {
		t.Fatalf("expected push to block on company GUID mismatch")
	}

	// Restore correct GUID
	mockCfg.mu.Lock()
	mockCfg.companiesXML = newDefaultMockTally().companiesXML
	mockCfg.mu.Unlock()

	// 2. voucherDate < BooksFrom (2026-03-20 < 2026-04-01)
	req := env.defaultPushReq(tally.EntryKindInvoice)
	req.VoucherDate = "2026-03-20"
	if _, err := env.svc.PushVoucher(req); err == nil {
		t.Fatalf("expected push to block when voucherDate < BooksFrom")
	}

	// 3. voucherDate <= tally_lock_date (set lock date 2026-12-20, voucherDate 2026-12-16)
	_, err := env.svc.SaveSettings(models.TallySettingsInput{
		ServerURL:              srv.URL,
		TallyCompanyName:       "Test Import Company",
		TallyCompanyGUID:       "guid-abc-123",
		TallyLockDate:          "2026-12-20",
		InvoiceVoucherType:     "Purchase",
		BOEVoucherType:         "Import Purchases",
		DefaultPurchaseLedger:  "Raw Materials - Imported",
		IGSTLedger:             "IGST Receivable (IMPORT)",
		CustomsDutyLedger:      "Customs Duty Paid(Raw Matl)",
		CustomsAdvanceLedger:   "Customs Duty Advance",
		InvoiceSupplierRefType: "New Ref",
		BOEAdvanceRefType:      "New Ref",
		ReadTimeoutSec:         2,
		WriteTimeoutSec:           2,
		LivePushEnabled:           true,
		LiveDuplicateCheckEnabled: true,
		AIFirewallEnabled:         true,
	})
	if err != nil {
		t.Fatalf("update lock date: %v", err)
	}
	if _, err := env.svc.PushVoucher(env.defaultPushReq(tally.EntryKindInvoice)); err == nil {
		t.Fatalf("expected push to block when voucherDate <= tally_lock_date")
	}

	// Restore lock date to 2026-03-31
	env.configureDefaultSettingsAndMappings(srv.URL, true)

	// 4. FY mismatch warning when voucherDate FY (2026-27) differs from BE FY (update BE date to 2026-03-25 -> FY 2025-26)
	if _, err := env.db.Exec(`UPDATE boe_details SET be_date = '2026-03-25' WHERE id = ?`, env.boeID); err != nil {
		t.Fatalf("update be_date: %v", err)
	}
	report, err := env.svc.RunSafetyCheck(env.defaultPushReq(tally.EntryKindInvoice))
	if err != nil {
		t.Fatalf("RunSafetyCheck: %v", err)
	}
	if !report.CanPush {
		t.Fatalf("expected FY mismatch to warn without blocking, got blocking=%v", report.BlockingReasons)
	}
	foundFYWarn := false
	for _, w := range report.Warnings {
		if strings.Contains(strings.ToLower(w), "fy") {
			foundFYWarn = true
			break
		}
	}
	if !foundFYWarn {
		t.Fatalf("expected FY mismatch warning, got warnings=%v", report.Warnings)
	}

	// 5. Manual numbering block when Tally VoucherType has NumberingMethod == "Manual"
	mockCfg.mu.Lock()
	mockCfg.voucherTypesXML = `<ENVELOPE><BODY><DATA><COLLECTION>
		<VOUCHERTYPE NAME="Purchase"><NAME>Purchase</NAME><PARENT>Purchase</PARENT><NUMBERINGMETHOD>Manual</NUMBERINGMETHOD></VOUCHERTYPE>
		<VOUCHERTYPE NAME="Import Purchases"><NAME>Import Purchases</NAME><PARENT>Purchase</PARENT><NUMBERINGMETHOD>Automatic</NUMBERINGMETHOD></VOUCHERTYPE>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()
	if _, err := env.svc.PushVoucher(env.defaultPushReq(tally.EntryKindInvoice)); err == nil || !strings.Contains(err.Error(), "Manual") {
		t.Fatalf("expected Manual numbering block, got err=%v", err)
	}

	// 6. Supplying VoucherNumber unblocks Manual numbering
	reqWithNum := env.defaultPushReq(tally.EntryKindInvoice)
	reqWithNum.VoucherNumber = "PUR/26-27/901"
	repWithNum, err := env.svc.RunSafetyCheck(reqWithNum)
	if err != nil || !repWithNum.CanPush {
		t.Fatalf("expected Manual numbering with supplied VoucherNumber to pass, got canPush=%v blocking=%v err=%v", repWithNum.CanPush, repWithNum.BlockingReasons, err)
	}
}

func TestPushVoucher_ManualNumberingSuppliedAndDuplicateBlocked(t *testing.T) {
	env := setupTestEnv(t, "COMP-1")
	mockCfg := newDefaultMockTally()
	mockCfg.voucherTypesXML = `<ENVELOPE><BODY><DATA><COLLECTION>
		<VOUCHERTYPE NAME="Purchase"><NAME>Purchase</NAME><PARENT>Purchase</PARENT><NUMBERINGMETHOD>Automatic</NUMBERINGMETHOD></VOUCHERTYPE>
		<VOUCHERTYPE NAME="Import Purchases"><NAME>Import Purchases</NAME><PARENT>Purchase</PARENT><NUMBERINGMETHOD>Manual</NUMBERINGMETHOD></VOUCHERTYPE>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	var lastImport string
	mockCfg.importResponseFn = func(body string) string {
		lastImport = body
		return `<RESPONSE><CREATED>1</CREATED><ALTERED>0</ALTERED><ERRORS>0</ERRORS><EXCEPTIONS>0</EXCEPTIONS><LASTMID>7701</LASTMID></RESPONSE>`
	}
	srv := startMockTallyServer(t, mockCfg)
	env.configureDefaultSettingsAndMappings(srv.URL, true)

	if _, err := env.svc.SyncFromTally(); err != nil {
		t.Fatalf("SyncFromTally: %v", err)
	}

	// Preview exposes NumberingMethod from synced cache
	previews, err := env.svc.PreviewShipmentVouchers(env.shipmentID)
	if err != nil || previews.BOE == nil || previews.BOE.NumberingMethod != "Manual" {
		t.Fatalf("expected BOE preview NumberingMethod=Manual, got %+v err=%v", previews.BOE, err)
	}

	// Without VoucherNumber, BOE push is blocked
	req := env.defaultPushReq(tally.EntryKindBOE)
	if _, err := env.svc.PushVoucher(req); err == nil || !strings.Contains(err.Error(), "Manual") {
		t.Fatalf("expected Manual numbering block without VoucherNumber, got err=%v", err)
	}

	// Duplicate manual VoucherNumber already in Tally is blocked in Check 5
	mockCfg.mu.Lock()
	mockCfg.existingVouchers = `<ENVELOPE><BODY><DATA><COLLECTION>
		<VOUCHER REMOTEID="OTHER-REMOTE"><MASTERID>55</MASTERID><VOUCHERNUMBER>IMP/26-27/001</VOUCHERNUMBER><VOUCHERTYPENAME>Import Purchases</VOUCHERTYPENAME><DATE>20261216</DATE><REFERENCE>OTHER-REF</REFERENCE><REMOTEID>OTHER-REMOTE</REMOTEID><AMOUNT>-1000.00</AMOUNT></VOUCHER>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	req.VoucherNumber = "IMP/26-27/001"
	if _, err := env.svc.PushVoucher(req); err == nil || !strings.Contains(err.Error(), "VOUCHER_NUMBER") {
		t.Fatalf("expected duplicate manual voucher number block (VOUCHER_NUMBER), got err=%v", err)
	}

	// Clear existing duplicate and push with fresh manual VoucherNumber
	mockCfg.mu.Lock()
	mockCfg.existingVouchers = `<ENVELOPE><BODY><DATA><COLLECTION></COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	req.VoucherNumber = "IMP/26-27/002"
	res, err := env.svc.PushVoucher(req)
	if err != nil || res.Status != "PUSHED" {
		t.Fatalf("expected BOE push with manual VoucherNumber to succeed, got res=%+v err=%v", res, err)
	}
	if res.TallyVoucherNumber != "IMP/26-27/002" {
		t.Fatalf("expected TallyVoucherNumber fallback to IMP/26-27/002, got %q", res.TallyVoucherNumber)
	}

	if !strings.Contains(lastImport, "<VOUCHERNUMBER>IMP/26-27/002</VOUCHERNUMBER>") {
		t.Fatalf("expected <VOUCHERNUMBER>IMP/26-27/002</VOUCHERNUMBER> in sent XML, got:\n%s", lastImport)
	}
}

func TestPushVoucher_AgstRefMissingOrInsufficientBill(t *testing.T) {
	env := setupTestEnv(t, "COMP-1")
	mockCfg := newDefaultMockTally()
	srv := startMockTallyServer(t, mockCfg)
	env.configureDefaultSettingsAndMappings(srv.URL, true)

	// Switch boe_advance_ref_type to Agst Ref
	_, err := env.svc.SaveSettings(models.TallySettingsInput{
		ServerURL:              srv.URL,
		TallyCompanyName:       "Test Import Company",
		TallyCompanyGUID:       "guid-abc-123",
		TallyLockDate:          "2026-03-31",
		InvoiceVoucherType:     "Purchase",
		BOEVoucherType:         "Import Purchases",
		DefaultPurchaseLedger:  "Raw Materials - Imported",
		IGSTLedger:             "IGST Receivable (IMPORT)",
		CustomsDutyLedger:      "Customs Duty Paid(Raw Matl)",
		CustomsAdvanceLedger:   "Customs Duty Advance",
		InvoiceSupplierRefType: "New Ref",
		BOEAdvanceRefType:      "Agst Ref",
		ReadTimeoutSec:         2,
		WriteTimeoutSec:           2,
		LivePushEnabled:           true,
		LiveDuplicateCheckEnabled: true,
		AIFirewallEnabled:         true,
	})
	if err != nil {
		t.Fatalf("SaveSettings Agst Ref: %v", err)
	}

	// 1. Missing pending bill -> blocked
	if _, err := env.svc.PushVoucher(env.defaultPushReq(tally.EntryKindBOE)); err == nil {
		t.Fatalf("expected push to block when Agst Ref bill is missing in Tally")
	}

	// 2. Insufficient pending bill (100000 < 325293) -> blocked
	mockCfg.mu.Lock()
	mockCfg.pendingBillsXML = `<ENVELOPE><BODY><DATA><COLLECTION>
		<BILL NAME="4808561/03.11.26"><NAME>4808561/03.11.26</NAME><PARENT>Customs Duty Advance</PARENT><BILLDATE>20261103</BILLDATE><CLOSINGBALANCE>-100000.00</CLOSINGBALANCE></BILL>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	if _, err := env.svc.PushVoucher(env.defaultPushReq(tally.EntryKindBOE)); err == nil {
		t.Fatalf("expected push to block when Agst Ref pending bill < grandTotalINR")
	}

	// 3. Sufficient pending bill (418069 >= 418069) -> succeeds
	mockCfg.mu.Lock()
	mockCfg.pendingBillsXML = `<ENVELOPE><BODY><DATA><COLLECTION>
		<BILL NAME="4808561/03.11.26"><NAME>4808561/03.11.26</NAME><PARENT>Customs Duty Advance</PARENT><BILLDATE>20261103</BILLDATE><CLOSINGBALANCE>-418069.00</CLOSINGBALANCE></BILL>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	res, err := env.svc.PushVoucher(env.defaultPushReq(tally.EntryKindBOE))
	if err != nil || res.Status != "PUSHED" {
		t.Fatalf("expected BOE push with sufficient Agst Ref bill to succeed, got res=%+v err=%v", res, err)
	}
}

func TestPushVoucher_TimeoutBecomesUnknownAndVerifies(t *testing.T) {
	env := setupTestEnv(t, "COMP-1")
	mockCfg := newDefaultMockTally()
	mockCfg.importDelay = 2500 * time.Millisecond
	srv := startMockTallyServer(t, mockCfg)
	env.configureDefaultSettingsAndMappings(srv.URL, true)

	// Set write_timeout_sec = 1s
	if _, err := env.db.Exec(`UPDATE tally_settings SET write_timeout_sec = 1 WHERE id = 1`); err != nil {
		t.Fatalf("set write_timeout_sec: %v", err)
	}

	res, err := env.svc.PushVoucher(env.defaultPushReq(tally.EntryKindInvoice))
	if err != nil {
		t.Fatalf("expected UNKNOWN TallyPushResult without error, got err=%v", err)
	}
	if res.Status != "UNKNOWN" || res.LogID == "" {
		t.Fatalf("expected status UNKNOWN with LogID, got %+v", res)
	}

	// Second push must be blocked by active UNKNOWN lock
	if _, err := env.svc.PushVoucher(env.defaultPushReq(tally.EntryKindInvoice)); err == nil {
		t.Fatalf("expected second push to be blocked while status is UNKNOWN")
	}

	// Case A: VerifyPushStatus finds voucher by REMOTEID -> resolves to PUSHED
	mockCfg.mu.Lock()
	mockCfg.existingVouchers = `<ENVELOPE><BODY><DATA><COLLECTION>
		<VOUCHER>
			<MASTERID>55123</MASTERID>
			<VOUCHERNUMBER>PUR/26-27/099</VOUCHERNUMBER>
			<VOUCHERTYPENAME>Purchase</VOUCHERTYPENAME>
			<DATE>20261216</DATE>
			<REFERENCE>CNF-2610-03/08.10.26</REFERENCE>
			<REMOTEID>` + res.RemoteID + `</REMOTEID>
			<AMOUNT>-1507369.00</AMOUNT>
		</VOUCHER>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	ver, err := env.svc.VerifyPushStatus(res.LogID)
	if err != nil {
		t.Fatalf("VerifyPushStatus(found): %v", err)
	}
	if !ver.FoundInTally || ver.CurrentStatus != "PUSHED" || ver.TallyMasterID != "55123" {
		t.Fatalf("expected PUSHED with MasterID 55123, got %+v", ver)
	}

	// Case B: BOE timeout -> VerifyPushStatus finds absent -> FAILED
	boeRes, err := env.svc.PushVoucher(env.defaultPushReq(tally.EntryKindBOE))
	if err != nil || boeRes.Status != "UNKNOWN" {
		t.Fatalf("expected BOE UNKNOWN, got res=%+v err=%v", boeRes, err)
	}
	mockCfg.mu.Lock()
	mockCfg.existingVouchers = `<ENVELOPE><BODY><DATA><COLLECTION></COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	verBOE, err := env.svc.VerifyPushStatus(boeRes.LogID)
	if err != nil {
		t.Fatalf("VerifyPushStatus(absent): %v", err)
	}
	if verBOE.FoundInTally || verBOE.CurrentStatus != "FAILED" {
		t.Fatalf("expected FAILED when absent in Tally, got %+v", verBOE)
	}
}

func TestPushVoucher_AlteredBecomesIncident(t *testing.T) {
	env := setupTestEnv(t, "COMP-1")
	mockCfg := newDefaultMockTally()
	mockCfg.importResponseXML = `<RESPONSE><CREATED>0</CREATED><ALTERED>1</ALTERED><ERRORS>0</ERRORS><LASTVCHID>444</LASTVCHID><VCHNUMBER>PUR/ALT/1</VCHNUMBER></RESPONSE>`
	srv := startMockTallyServer(t, mockCfg)
	env.configureDefaultSettingsAndMappings(srv.URL, true)

	res, err := env.svc.PushVoucher(env.defaultPushReq(tally.EntryKindInvoice))
	if err != nil {
		t.Fatalf("expected INCIDENT TallyPushResult, got err=%v", err)
	}
	if res.Status != "INCIDENT" || res.AlteredCount != 1 {
		t.Fatalf("expected INCIDENT with AlteredCount=1, got %+v", res)
	}

	// Subsequent push blocked
	if _, err := env.svc.PushVoucher(env.defaultPushReq(tally.EntryKindInvoice)); err == nil {
		t.Fatalf("expected push to block while INCIDENT lock is active")
	}

	// ResetPushLock requires non-empty reason
	if err := env.svc.ResetPushLock(res.LogID, "   "); err == nil {
		t.Fatalf("expected ResetPushLock to reject empty reason")
	}

	// ResetPushLock must reject when voucher is still present in Tally
	mockCfg.mu.Lock()
	mockCfg.existingVouchers = `<ENVELOPE><BODY><DATA><COLLECTION>
		<VOUCHER><MASTERID>444</MASTERID><VOUCHERNUMBER>PUR/ALT/1</VOUCHERNUMBER><VOUCHERTYPENAME>Purchase</VOUCHERTYPENAME><DATE>20261216</DATE><REMOTEID>` + res.RemoteID + `</REMOTEID></VOUCHER>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()
	if err := env.svc.ResetPushLock(res.LogID, "Still present test"); err == nil {
		t.Fatalf("expected ResetPushLock to block while voucher still exists in Tally")
	}

	// Confirm absent in Tally -> ResetPushLock transitions INCIDENT -> RESET
	mockCfg.mu.Lock()
	mockCfg.existingVouchers = `<ENVELOPE><BODY><DATA><COLLECTION></COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()
	if err := env.svc.ResetPushLock(res.LogID, "Operator deleted duplicate in Tally"); err != nil {
		t.Fatalf("ResetPushLock failed: %v", err)
	}
	logs, err := env.svc.ListPushLogs(env.shipmentID)
	if err != nil || len(logs) != 1 || logs[0].Status != "RESET" {
		t.Fatalf("expected log status RESET, got %+v (err=%v)", logs, err)
	}
}

func TestExportXML_OfflineChecksAndAdoptOnLivePush(t *testing.T) {
	env := setupTestEnv(t, "COMP-1")
	// Unreachable port & live_push_enabled = false: offline XML export must still succeed!
	env.configureDefaultSettingsAndMappings("http://127.0.0.1:59999", false)

	xmlRes, err := env.svc.ExportVoucherXML(env.defaultPushReq(tally.EntryKindInvoice))
	if err != nil {
		t.Fatalf("ExportVoucherXML failed: %v", err)
	}
	if xmlRes.BooksPeriodVerified {
		t.Fatalf("expected BooksPeriodVerified=false on offline XML export")
	}
	if !strings.Contains(xmlRes.XMLContent, `ACTION="Create"`) || !strings.Contains(xmlRes.XMLContent, xmlRes.RemoteID) {
		t.Fatalf("exported XML missing Create action or REMOTEID: %s", xmlRes.XMLContent)
	}

	// Now user manually imported the XML into Tally and enabled Live Push
	mockCfg := newDefaultMockTally()
	mockCfg.existingVouchers = `<ENVELOPE><BODY><DATA><COLLECTION>
		<VOUCHER>
			<MASTERID>7711</MASTERID>
			<VOUCHERNUMBER>PUR/XML/77</VOUCHERNUMBER>
			<VOUCHERTYPENAME>Purchase</VOUCHERTYPENAME>
			<DATE>20261216</DATE>
			<REFERENCE>CNF-2610-03/08.10.26</REFERENCE>
			<REMOTEID>` + xmlRes.RemoteID + `</REMOTEID>
			<AMOUNT>-1507369.00</AMOUNT>
		</VOUCHER>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	srv := startMockTallyServer(t, mockCfg)
	env.configureDefaultSettingsAndMappings(srv.URL, true)

	pushRes, err := env.svc.PushVoucher(env.defaultPushReq(tally.EntryKindInvoice))
	if err != nil {
		t.Fatalf("PushVoucher adopt failed: %v", err)
	}
	if !pushRes.Adopted || pushRes.Status != "PUSHED" || pushRes.LogID != xmlRes.LogID {
		t.Fatalf("expected existing XML_EXPORTED row %s to be adopted as PUSHED, got %+v", xmlRes.LogID, pushRes)
	}
	if mockCfg.importCalls != 0 {
		t.Fatalf("expected 0 Import Data calls when adopting XML_EXPORTED voucher, got %d", mockCfg.importCalls)
	}
}

func TestSetDB_WaitsForPushAndRecoversStuckPushing(t *testing.T) {
	env1 := setupTestEnv(t, "COMP-1")
	env2 := setupTestEnv(t, "COMP-2")

	// Seed a stuck PUSHING row in COMP-2's DB before switching
	if _, err := env2.db.Exec(`
		INSERT INTO tally_voucher_logs (
			id, shipment_id, boe_id, boe_calc_id, entry_kind, voucher_type, voucher_date,
			total_amount_inr, primary_ref_no, boe_ref_no, ref_type, narration, remote_id,
			status, request_xml, pushed_by, pushed_at
		) VALUES (
			'stuck-log-comp2', ?, ?, ?, 'INVOICE', 'Purchase', '2026-12-16',
			1507369, 'CNF-2610-03/08.10.26', '', 'New Ref', 'Stuck', 'IMPMGR-COMP-2-STUCK-INVOICE',
			'PUSHING', '<ENVELOPE/>', 'admin', '2026-12-16T10:00:00Z'
		)`, env2.shipmentID, env2.boeID, env2.boeCalcID); err != nil {
		t.Fatalf("seed stuck PUSHING row in COMP-2: %v", err)
	}

	mockCfg := newDefaultMockTally()
	mockCfg.importStartedCh = make(chan struct{})
	mockCfg.importReleaseCh = make(chan struct{})
	srv := startMockTallyServer(t, mockCfg)
	env1.configureDefaultSettingsAndMappings(srv.URL, true)

	pushDone := make(chan struct{})
	var pushRes models.TallyPushResult
	var pushErr error
	go func() {
		defer close(pushDone)
		pushRes, pushErr = env1.svc.PushVoucher(env1.defaultPushReq(tally.EntryKindInvoice))
	}()

	// Wait until mock Tally receives the Import Data HTTP request (meaning PushVoucher holds mu)
	select {
	case <-mockCfg.importStartedCh:
	case <-pushDone:
		t.Fatalf("PushVoucher exited before reaching Import Data HTTP call: res=%+v err=%v", pushRes, pushErr)
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for PushVoucher to reach Import Data HTTP call")
	}
	if !env1.svc.IsPushInProgress() {
		t.Fatalf("expected IsPushInProgress() == true while push is in flight")
	}

	setDBDone := make(chan struct{})
	go func() {
		defer close(setDBDone)
		env1.svc.SetDB(env2.db, "COMP-2")
	}()

	// SetDB must wait for PushVoucher to finish
	select {
	case <-setDBDone:
		t.Fatalf("SetDB returned while PushVoucher was still holding mutex")
	case <-time.After(100 * time.Millisecond):
	}

	// Release HTTP response -> PushVoucher completes on COMP-1's DB, then SetDB proceeds on COMP-2's DB
	close(mockCfg.importReleaseCh)
	<-pushDone
	<-setDBDone

	if pushErr != nil || pushRes.Status != "PUSHED" {
		t.Fatalf("expected COMP-1 push to succeed, got res=%+v err=%v", pushRes, pushErr)
	}
	if env1.svc.IsPushInProgress() {
		t.Fatalf("expected IsPushInProgress() == false after push finished")
	}

	// COMP-1's DB must have the PUSHED row; COMP-2's DB must NOT have COMP-1's log
	var comp1Count int
	if err := env1.db.QueryRow(`SELECT COUNT(*) FROM tally_voucher_logs WHERE shipment_id = ? AND status = 'PUSHED'`, env1.shipmentID).Scan(&comp1Count); err != nil || comp1Count != 1 {
		t.Fatalf("expected 1 PUSHED log in COMP-1 DB, got %d (err=%v)", comp1Count, err)
	}
	var comp2RemoteCount int
	if err := env2.db.QueryRow(`SELECT COUNT(*) FROM tally_voucher_logs WHERE remote_id = ?`, pushRes.RemoteID).Scan(&comp2RemoteCount); err != nil || comp2RemoteCount != 0 {
		t.Fatalf("expected 0 COMP-1 logs in COMP-2 DB, got %d (err=%v)", comp2RemoteCount, err)
	}

	// COMP-2's stuck PUSHING row must have been recovered to UNKNOWN by SetDB
	var stuckStatus string
	if err := env2.db.QueryRow(`SELECT status FROM tally_voucher_logs WHERE id = 'stuck-log-comp2'`).Scan(&stuckStatus); err != nil || stuckStatus != "UNKNOWN" {
		t.Fatalf("expected COMP-2 stuck PUSHING row recovered to UNKNOWN, got %q (err=%v)", stuckStatus, err)
	}
}

func TestPushBothVouchers_IndependentSequential(t *testing.T) {
	env := setupTestEnv(t, "COMP-1")
	mockCfg := newDefaultMockTally()
	mockCfg.importResponseFn = func(body string) string {
		if strings.Contains(body, `VCHTYPE="Import Purchases"`) {
			return `<RESPONSE><CREATED>0</CREATED><ALTERED>0</ALTERED><ERRORS>1</ERRORS><LINEERROR>Cost centre allocation missing</LINEERROR></RESPONSE>`
		}
		return `<RESPONSE><CREATED>1</CREATED><ALTERED>0</ALTERED><ERRORS>0</ERRORS><LASTVCHID>111</LASTVCHID><VCHNUMBER>PUR/1</VCHNUMBER></RESPONSE>`
	}
	srv := startMockTallyServer(t, mockCfg)
	env.configureDefaultSettingsAndMappings(srv.URL, true)

	bothRes, err := env.svc.PushBothVouchers(
		env.defaultPushReq(tally.EntryKindInvoice),
		env.defaultPushReq(tally.EntryKindBOE),
	)
	if err != nil {
		t.Fatalf("PushBothVouchers returned unexpected error: %v", err)
	}
	if bothRes.AllSucceeded {
		t.Fatalf("expected AllSucceeded=false when BOE fails")
	}
	if bothRes.Invoice == nil || bothRes.Invoice.Status != "PUSHED" {
		t.Fatalf("expected Invoice to remain PUSHED, got %+v", bothRes.Invoice)
	}
	if bothRes.BOE == nil || bothRes.BOE.Status != "FAILED" {
		t.Fatalf("expected BOE to log FAILED, got %+v", bothRes.BOE)
	}

	logs, err := env.svc.ListPushLogs(env.shipmentID)
	if err != nil || len(logs) != 2 {
		t.Fatalf("expected 2 logs, got %d (err=%v)", len(logs), err)
	}
}

func TestDriftDetection_AfterBOEEdit(t *testing.T) {
	env := setupTestEnv(t, "COMP-1")
	mockCfg := newDefaultMockTally()
	srv := startMockTallyServer(t, mockCfg)
	env.configureDefaultSettingsAndMappings(srv.URL, true)

	res, err := env.svc.PushVoucher(env.defaultPushReq(tally.EntryKindBOE))
	if err != nil || res.Status != "PUSHED" {
		t.Fatalf("push BOE failed: res=%+v err=%v", res, err)
	}

	// Mutate boe_calculations calculation_result_json to simulate post-push BOE edit
	var result models.BOECalculationResult
	var rawRes string
	if err := env.db.QueryRow(`SELECT calculation_result_json FROM boe_calculations WHERE id = ?`, env.boeCalcID).Scan(&rawRes); err != nil {
		t.Fatalf("read calc result: %v", err)
	}
	if err := json.Unmarshal([]byte(rawRes), &result); err != nil {
		t.Fatalf("unmarshal calc result: %v", err)
	}
	result.IGSTTotal += 500
	result.CustomsDutyTotal += 500
	editedJSON, _ := json.Marshal(result)
	if _, err := env.db.Exec(`UPDATE boe_calculations SET calculation_result_json = ? WHERE id = ?`, string(editedJSON), env.boeCalcID); err != nil {
		t.Fatalf("update boe_calculations: %v", err)
	}

	rows, err := env.svc.ListEligibleShipments("")
	if err != nil || len(rows) != 1 {
		t.Fatalf("ListEligibleShipments failed: len=%d err=%v", len(rows), err)
	}
	if !rows[0].ChangedAfterPush || !rows[0].BOEChangedAfterPush {
		t.Fatalf("expected ChangedAfterPush=true and BOEChangedAfterPush=true, got %+v", rows[0])
	}
	if len(rows[0].DriftDiffs) == 0 {
		t.Fatalf("expected non-empty DriftDiffs, got %+v", rows[0])
	}
}

func TestSyncMastersAndAuditTrail(t *testing.T) {
	env := setupTestEnv(t, "COMP-1")
	mockCfg := newDefaultMockTally()
	srv := startMockTallyServer(t, mockCfg)
	env.configureDefaultSettingsAndMappings(srv.URL, true)

	conn, err := env.svc.TestConnection("", 0)
	if err != nil || !conn.Connected || len(conn.LoadedCompanies) != 1 {
		t.Fatalf("TestConnection failed: %+v err=%v", conn, err)
	}

	syncRes, err := env.svc.SyncFromTally()
	if err != nil || syncRes.LedgerCount != 5 || syncRes.VoucherTypeCount != 2 {
		t.Fatalf("SyncFromTally failed: %+v err=%v", syncRes, err)
	}

	masters, err := env.svc.GetCachedMasters()
	if err != nil || len(masters.Ledgers) != 5 || len(masters.VoucherTypes) != 2 || masters.LastSyncedAt == "" {
		t.Fatalf("GetCachedMasters failed: %+v err=%v", masters, err)
	}

	mappings, err := env.svc.GetMappings()
	if err != nil || len(mappings.SupplierMappings) != 1 || mappings.SupplierMappings[0].IsBillwiseOn == nil || !*mappings.SupplierMappings[0].IsBillwiseOn {
		t.Fatalf("GetMappings failed: %+v err=%v", mappings, err)
	}

	if _, err := env.svc.PushVoucher(env.defaultPushReq(tally.EntryKindInvoice)); err != nil {
		t.Fatalf("PushVoucher failed: %v", err)
	}

	var auditCount int
	if err := env.db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE table_name IN ('tally_settings', 'tally_mappings', 'tally_voucher_logs')`).Scan(&auditCount); err != nil || auditCount < 4 {
		t.Fatalf("expected >=4 tally audit_logs rows, got %d (err=%v)", auditCount, err)
	}
}

func TestVerifyPushStatus_XMLExportedConflictWithActivePushed(t *testing.T) {
	env := setupTestEnv(t, "COMP-1")
	mockCfg := newDefaultMockTally()
	srv := startMockTallyServer(t, mockCfg)
	env.configureDefaultSettingsAndMappings(srv.URL, true)

	// 1. Export XML (XML_EXPORTED) without importing it into Tally
	xmlRes, err := env.svc.ExportVoucherXML(env.defaultPushReq(tally.EntryKindInvoice))
	if err != nil {
		t.Fatalf("ExportVoucherXML failed: %v", err)
	}

	// 2. Push live (PUSHED) while Tally does not yet have the XML voucher
	pushRes, err := env.svc.PushVoucher(env.defaultPushReq(tally.EntryKindInvoice))
	if err != nil || pushRes.Status != "PUSHED" {
		t.Fatalf("live PushVoucher failed: res=%+v err=%v", pushRes, err)
	}

	// 3. Tally now contains the live PUSHED voucher under the same REMOTEID
	mockCfg.mu.Lock()
	mockCfg.existingVouchers = `<ENVELOPE><BODY><DATA><COLLECTION>
		<VOUCHER>
			<MASTERID>9001</MASTERID>
			<VOUCHERNUMBER>PUR/26-27/001</VOUCHERNUMBER>
			<VOUCHERTYPENAME>Purchase</VOUCHERTYPENAME>
			<DATE>20261216</DATE>
			<REFERENCE>CNF-2610-03/08.10.26</REFERENCE>
			<REMOTEID>` + pushRes.RemoteID + `</REMOTEID>
			<AMOUNT>-1507369.00</AMOUNT>
		</VOUCHER>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	// 4. VerifyPushStatus on the superseded XML_EXPORTED log must return a clear active-lock error (not SQLite UNIQUE error)
	_, verErr := env.svc.VerifyPushStatus(xmlRes.LogID)
	if verErr == nil {
		t.Fatalf("expected VerifyPushStatus on superseded XML_EXPORTED log to fail when active PUSHED log exists")
	}
	if strings.Contains(verErr.Error(), "UNIQUE constraint") {
		t.Fatalf("expected clean domain conflict message, got raw SQLite error: %v", verErr)
	}
	if !strings.Contains(verErr.Error(), "active push lock") || !strings.Contains(verErr.Error(), pushRes.LogID) {
		t.Fatalf("expected active push lock conflict naming %s, got: %v", pushRes.LogID, verErr)
	}
}

func TestDriftDetection_AfterBOECalcDeleteAndBOEUnlink(t *testing.T) {
	// Subcase A: unlinking BOE after push surfaces ChangedAfterPush + boeLink diff
	envUnlink := setupTestEnv(t, "COMP-1")
	mockCfg := newDefaultMockTally()
	srv := startMockTallyServer(t, mockCfg)
	envUnlink.configureDefaultSettingsAndMappings(srv.URL, true)

	if res, err := envUnlink.svc.PushVoucher(envUnlink.defaultPushReq(tally.EntryKindBOE)); err != nil || res.Status != "PUSHED" {
		t.Fatalf("push BOE failed: res=%+v err=%v", res, err)
	}
	if _, err := envUnlink.db.Exec(`UPDATE shipments SET boe_id = NULL WHERE id = ?`, envUnlink.shipmentID); err != nil {
		t.Fatalf("unlink shipment boe_id: %v", err)
	}
	if _, err := envUnlink.db.Exec(`UPDATE boe_calculations SET boe_id = NULL WHERE shipment_id = ?`, envUnlink.shipmentID); err != nil {
		t.Fatalf("unlink boe_calculations boe_id: %v", err)
	}

	rowsUnlink, err := envUnlink.svc.ListEligibleShipments("")
	if err != nil || len(rowsUnlink) != 1 {
		t.Fatalf("ListEligibleShipments after unlink failed: len=%d err=%v", len(rowsUnlink), err)
	}
	if !rowsUnlink[0].ChangedAfterPush || !rowsUnlink[0].BOEChangedAfterPush {
		t.Fatalf("expected ChangedAfterPush=true and BOEChangedAfterPush=true after BOE unlink, got %+v", rowsUnlink[0])
	}
	hasBOELinkDiff := false
	for _, d := range rowsUnlink[0].DriftDiffs {
		if d.Field == "boeLink" {
			hasBOELinkDiff = true
			break
		}
	}
	if !hasBOELinkDiff {
		t.Fatalf("expected boeLink DriftDiff after BOE unlink, got %+v", rowsUnlink[0].DriftDiffs)
	}

	// Subcase B: soft-deleting boe_calculations AND unlinking shipment boe_id still surfaces row + ChangedAfterPush
	envDel := setupTestEnv(t, "COMP-1")
	envDel.configureDefaultSettingsAndMappings(srv.URL, true)
	if res, err := envDel.svc.PushVoucher(envDel.defaultPushReq(tally.EntryKindInvoice)); err != nil || res.Status != "PUSHED" {
		t.Fatalf("push INVOICE failed: res=%+v err=%v", res, err)
	}
	if _, err := envDel.db.Exec(`UPDATE boe_calculations SET deleted_at = '2026-12-16T12:00:00Z' WHERE id = ?`, envDel.boeCalcID); err != nil {
		t.Fatalf("soft-delete boe_calculations: %v", err)
	}
	if _, err := envDel.db.Exec(`UPDATE shipments SET boe_id = NULL WHERE id = ?`, envDel.shipmentID); err != nil {
		t.Fatalf("clear shipment boe_id: %v", err)
	}

	rowsDel, err := envDel.svc.ListEligibleShipments("")
	if err != nil || len(rowsDel) != 1 {
		t.Fatalf("ListEligibleShipments after calc delete failed: len=%d err=%v", len(rowsDel), err)
	}
	if !rowsDel[0].ChangedAfterPush || !rowsDel[0].InvoiceChangedAfterPush {
		t.Fatalf("expected ChangedAfterPush=true and InvoiceChangedAfterPush=true after calc delete, got %+v", rowsDel[0])
	}
	hasCalcDiff := false
	for _, d := range rowsDel[0].DriftDiffs {
		if d.Field == "boeCalculation" {
			hasCalcDiff = true
			break
		}
	}
	if !hasCalcDiff {
		t.Fatalf("expected boeCalculation DriftDiff after calc soft-delete, got %+v", rowsDel[0].DriftDiffs)
	}
}

func TestBeginDBSwitch_WaitsForPushAndRejectsNewCalls(t *testing.T) {
	env1 := setupTestEnv(t, "COMP-1")
	env2 := setupTestEnv(t, "COMP-2")

	mockCfg := newDefaultMockTally()
	mockCfg.importStartedCh = make(chan struct{})
	mockCfg.importReleaseCh = make(chan struct{})
	srv := startMockTallyServer(t, mockCfg)
	env1.configureDefaultSettingsAndMappings(srv.URL, true)
	env2.configureDefaultSettingsAndMappings(srv.URL, true)

	invReq := env1.defaultPushReq(tally.EntryKindInvoice)
	boeReq := env1.defaultPushReq(tally.EntryKindBOE)

	pushDone := make(chan struct{})
	var pushRes models.TallyPushResult
	var pushErr error
	go func() {
		defer close(pushDone)
		pushRes, pushErr = env1.svc.PushVoucher(invReq)
	}()

	select {
	case <-mockCfg.importStartedCh:
	case <-pushDone:
		t.Fatalf("PushVoucher exited before Import Data HTTP call: res=%+v err=%v", pushRes, pushErr)
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for PushVoucher to reach Import Data HTTP call")
	}

	// BeginDBSwitch must block while PushVoucher holds s.mu
	beginDone := make(chan struct{})
	go func() {
		defer close(beginDone)
		env1.svc.BeginDBSwitch()
	}()

	select {
	case <-beginDone:
		t.Fatalf("BeginDBSwitch returned while PushVoucher was still holding mutex")
	case <-time.After(100 * time.Millisecond):
	}

	// Release HTTP response -> PushVoucher finishes on COMP-1 DB, then BeginDBSwitch acquires mu and sets switching=true
	close(mockCfg.importReleaseCh)
	<-pushDone
	<-beginDone

	if pushErr != nil || pushRes.Status != "PUSHED" {
		t.Fatalf("expected COMP-1 push to succeed before switch, got res=%+v err=%v", pushRes, pushErr)
	}

	// While switching=true (between BeginDBSwitch and SetDB), mutating/push calls must be rejected
	if _, err := env1.svc.PushVoucher(boeReq); err == nil || !strings.Contains(err.Error(), "Waiting for company switch to finish") {
		t.Fatalf("expected PushVoucher during switch to fail with waiting message, got %v", err)
	}
	if _, err := env1.svc.PushBothVouchers(invReq, boeReq); err == nil || !strings.Contains(err.Error(), "Waiting for company switch to finish") {
		t.Fatalf("expected PushBothVouchers during switch to fail with waiting message, got %v", err)
	}
	if _, err := env1.svc.VerifyPushStatus(pushRes.LogID); err == nil || !strings.Contains(err.Error(), "Waiting for company switch to finish") {
		t.Fatalf("expected VerifyPushStatus during switch to fail with waiting message, got %v", err)
	}
	if err := env1.svc.ResetPushLock(pushRes.LogID, "test"); err == nil || !strings.Contains(err.Error(), "Waiting for company switch to finish") {
		t.Fatalf("expected ResetPushLock during switch to fail with waiting message, got %v", err)
	}
	if _, err := env1.svc.ExportVoucherXML(boeReq); err == nil || !strings.Contains(err.Error(), "Waiting for company switch to finish") {
		t.Fatalf("expected ExportVoucherXML during switch to fail with waiting message, got %v", err)
	}

	// SetDB clears switching=false and rebinds to COMP-2
	env1.svc.SetDB(env2.db, "COMP-2")

	// Operations resume on COMP-2's DB
	xmlRes, err := env1.svc.ExportVoucherXML(env2.defaultPushReq(tally.EntryKindInvoice))
	if err != nil {
		t.Fatalf("expected ExportVoucherXML on COMP-2 to succeed after SetDB, got %v", err)
	}
	if !strings.Contains(xmlRes.RemoteID, "COMP-2") {
		t.Fatalf("expected COMP-2 remoteId after SetDB, got %q", xmlRes.RemoteID)
	}
}

func TestDeliveryGate_BlocksPushAndXMLExportWhenRequireDeliveryEnabled(t *testing.T) {
	env := setupTestEnv(t, "COMP-1")
	mockCfg := newDefaultMockTally()
	srv := startMockTallyServer(t, mockCfg)

	// Default settings before SaveSettings must have RequireDeliveryForPush == true
	initialSettings, err := env.svc.GetSettings()
	if err != nil {
		t.Fatalf("initial GetSettings: %v", err)
	}
	if !initialSettings.RequireDeliveryForPush {
		t.Fatalf("expected default RequireDeliveryForPush == true, got false")
	}

	// Save settings with RequireDeliveryForPush enabled + live push enabled
	env.configureDefaultSettingsAndMappings(srv.URL, true)
	savedSettings, err := env.svc.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings after configure: %v", err)
	}
	if !savedSettings.RequireDeliveryForPush {
		t.Fatalf("expected RequireDeliveryForPush == true after configure, got false")
	}

	// Make shipment undelivered: status='docs-rcvd' and empty delivery dates
	if _, err := env.db.Exec(`UPDATE shipments SET status = 'docs-rcvd', factory_delivery_date = '', date_of_delivery = '' WHERE id = ?`, env.shipmentID); err != nil {
		t.Fatalf("clear delivery dates: %v", err)
	}

	// ListEligibleShipments must report Awaiting Delivery and DeliveryDone=false
	rows, err := env.svc.ListEligibleShipments("")
	if err != nil || len(rows) != 1 {
		t.Fatalf("ListEligibleShipments failed: len=%d err=%v", len(rows), err)
	}
	if rows[0].Eligible || rows[0].EligibilityBadge != "Awaiting Delivery" || rows[0].DeliveryDone || rows[0].ShipmentStatus != "docs-rcvd" {
		t.Fatalf("expected ineligible Awaiting Delivery with DeliveryDone=false, got %+v", rows[0])
	}

	// PreviewShipmentVouchers must also report Awaiting Delivery
	previews, err := env.svc.PreviewShipmentVouchers(env.shipmentID)
	if err != nil {
		t.Fatalf("PreviewShipmentVouchers: %v", err)
	}
	if previews.Eligible || previews.IneligibleReason != "Awaiting Delivery" {
		t.Fatalf("expected preview Eligible=false IneligibleReason='Awaiting Delivery', got eligible=%v reason=%q", previews.Eligible, previews.IneligibleReason)
	}

	// Supply VoucherDate on the request so Check 2 does not mask Check 1's Awaiting Delivery block
	req := models.TallyPushRequest{
		ShipmentID:   env.shipmentID,
		EntryKind:    tally.EntryKindInvoice,
		VoucherDate:  "2026-12-16",
		PrimaryRefNo: previews.Invoice.PrimaryRefNo,
		BOERefNo:     previews.Invoice.BOERefNo,
		Narration:    previews.Invoice.Narration,
	}

	// PushVoucher must be BLOCKED with Awaiting Delivery
	pushRes, pushErr := env.svc.PushVoucher(req)
	if pushErr == nil || pushRes.Status != "BLOCKED" || !strings.Contains(pushRes.Message, "Awaiting Delivery") {
		t.Fatalf("expected PushVoucher BLOCKED mentioning 'Awaiting Delivery', got res=%+v err=%v", pushRes, pushErr)
	}

	// ExportVoucherXML must also fail with Awaiting Delivery
	if _, xmlErr := env.svc.ExportVoucherXML(req); xmlErr == nil || !strings.Contains(xmlErr.Error(), "Awaiting Delivery") {
		t.Fatalf("expected ExportVoucherXML error mentioning 'Awaiting Delivery', got %v", xmlErr)
	}

	// Disable RequireDeliveryForPush in settings -> persists 0 in DB and immediately unblocks
	_, err = env.svc.SaveSettings(models.TallySettingsInput{
		ServerURL:              srv.URL,
		TallyCompanyName:       "Test Import Company",
		TallyCompanyGUID:       "guid-abc-123",
		TallyLockDate:          "2026-03-31",
		InvoiceVoucherType:     "Purchase",
		BOEVoucherType:         "Import Purchases",
		DefaultPurchaseLedger:  "Raw Materials - Imported",
		IGSTLedger:             "IGST Receivable (IMPORT)",
		CustomsDutyLedger:      "Customs Duty Paid(Raw Matl)",
		CustomsAdvanceLedger:   "Customs Duty Advance",
		InvoiceSupplierRefType: "New Ref",
		BOEAdvanceRefType:      "New Ref",
		ReadTimeoutSec:         2,
		WriteTimeoutSec:        2,
		LivePushEnabled:           true,
		RequireDeliveryForPush:    false,
		LiveDuplicateCheckEnabled: true,
		AIFirewallEnabled:         true,
	})
	if err != nil {
		t.Fatalf("SaveSettings RequireDeliveryForPush=false: %v", err)
	}

	afterSettings, err := env.svc.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings after disabling gate: %v", err)
	}
	if afterSettings.RequireDeliveryForPush {
		t.Fatalf("expected RequireDeliveryForPush == false, got true")
	}
	var dbFlag int
	if err := env.db.QueryRow(`SELECT require_delivery_for_push FROM tally_settings WHERE id = 1`).Scan(&dbFlag); err != nil || dbFlag != 0 {
		t.Fatalf("expected tally_settings.require_delivery_for_push = 0 in DB, got %d (err=%v)", dbFlag, err)
	}

	rowsAfter, err := env.svc.ListEligibleShipments("")
	if err != nil || len(rowsAfter) != 1 {
		t.Fatalf("ListEligibleShipments after disabling gate: len=%d err=%v", len(rowsAfter), err)
	}
	if !rowsAfter[0].Eligible || rowsAfter[0].EligibilityBadge != "Ready" || rowsAfter[0].DeliveryDone {
		t.Fatalf("expected Eligible=true Badge='Ready' DeliveryDone=false, got %+v", rowsAfter[0])
	}

	previewsAfter, err := env.svc.PreviewShipmentVouchers(env.shipmentID)
	if err != nil {
		t.Fatalf("PreviewShipmentVouchers after disabling gate: %v", err)
	}
	if !previewsAfter.Eligible || previewsAfter.IneligibleReason != "" {
		t.Fatalf("expected preview Eligible=true after disabling gate, got eligible=%v reason=%q", previewsAfter.Eligible, previewsAfter.IneligibleReason)
	}

	xmlRes, err := env.svc.ExportVoucherXML(req)
	if err != nil {
		t.Fatalf("expected ExportVoucherXML to succeed when RequireDeliveryForPush=false, got %v", err)
	}
	if xmlRes.XMLContent == "" {
		t.Fatalf("expected non-empty XMLContent")
	}

	pushOK, err := env.svc.PushVoucher(req)
	if err != nil || pushOK.Status != "PUSHED" {
		t.Fatalf("expected PushVoucher to succeed when RequireDeliveryForPush=false, got res=%+v err=%v", pushOK, err)
	}
}

func TestDeliveryGate_WarehouseContainersCountAsDelivered(t *testing.T) {
	env := setupTestEnv(t, "COMP-1")
	mockCfg := newDefaultMockTally()
	srv := startMockTallyServer(t, mockCfg)
	env.configureDefaultSettingsAndMappings(srv.URL, true)

	if _, err := env.db.Exec(`UPDATE shipments SET status = 'partially-delivered', factory_delivery_date = '', date_of_delivery = '' WHERE id = ?`, env.shipmentID); err != nil {
		t.Fatalf("update shipment status: %v", err)
	}

	if _, err := env.db.Exec(`INSERT INTO shipment_containers (id, shipment_id, container_number, delivery_status) VALUES
		('CNT-1', ?, 'CONT-001', 'DELIVERED'),
		('CNT-2', ?, 'CONT-002', 'IN_TRANSIT')`, env.shipmentID, env.shipmentID); err != nil {
		t.Fatalf("insert containers: %v", err)
	}

	rowsBefore, err := env.svc.ListEligibleShipments("")
	if err != nil || len(rowsBefore) != 1 {
		t.Fatalf("ListEligibleShipments before warehouse move: len=%d err=%v", len(rowsBefore), err)
	}
	if rowsBefore[0].Eligible || rowsBefore[0].EligibilityBadge != "Awaiting Delivery" || rowsBefore[0].DeliveryDone {
		t.Fatalf("expected Awaiting Delivery and DeliveryDone=false while one container is IN_TRANSIT, got %+v", rowsBefore[0])
	}

	if _, err := env.db.Exec(`UPDATE shipment_containers SET delivery_status = 'IN_WAREHOUSE' WHERE id = 'CNT-2'`); err != nil {
		t.Fatalf("update container to IN_WAREHOUSE: %v", err)
	}

	rowsAfter, err := env.svc.ListEligibleShipments("")
	if err != nil || len(rowsAfter) != 1 {
		t.Fatalf("ListEligibleShipments after warehouse move: len=%d err=%v", len(rowsAfter), err)
	}
	if !rowsAfter[0].Eligible || rowsAfter[0].EligibilityBadge != "Ready" || !rowsAfter[0].DeliveryDone {
		t.Fatalf("expected Eligible=true Badge='Ready' DeliveryDone=true after moving to warehouse, got %+v", rowsAfter[0])
	}

	previews, err := env.svc.PreviewShipmentVouchers(env.shipmentID)
	if err != nil {
		t.Fatalf("PreviewShipmentVouchers: %v", err)
	}
	if !previews.Eligible || previews.IneligibleReason != "" {
		t.Fatalf("expected preview Eligible=true, got eligible=%v reason=%q", previews.Eligible, previews.IneligibleReason)
	}

	req := models.TallyPushRequest{
		ShipmentID:   env.shipmentID,
		EntryKind:    tally.EntryKindInvoice,
		VoucherDate:  "2026-12-16",
		PrimaryRefNo: previews.Invoice.PrimaryRefNo,
		BOERefNo:     previews.Invoice.BOERefNo,
		Narration:    previews.Invoice.Narration,
	}
	xmlRes, err := env.svc.ExportVoucherXML(req)
	if err != nil {
		t.Fatalf("expected ExportVoucherXML to succeed when all containers delivered or in warehouse, got %v", err)
	}
	if xmlRes.XMLContent == "" {
		t.Fatalf("expected non-empty XMLContent")
	}
}

func TestMarkManualEntryDone_SingleBothAndPartialSkip(t *testing.T) {
	env := setupTestEnv(t, "COMP-1")
	mockCfg := newDefaultMockTally()
	srv := startMockTallyServer(t, mockCfg)
	env.configureDefaultSettingsAndMappings(srv.URL, true)

	// Invalid VoucherDate must fail cleanly
	if _, err := env.svc.MarkManualEntryDone(models.TallyManualDoneRequest{
		ShipmentID:  env.shipmentID,
		EntryKind:   tally.EntryKindInvoice,
		VoucherDate: "not-a-date",
	}); err == nil {
		t.Fatalf("expected invalid VoucherDate to fail")
	}

	// 1. Mark INVOICE alone -> creates MANUAL_DONE row with MANUAL- remote_id, fields, source_hash, and audit_logs row
	invRes, err := env.svc.MarkManualEntryDone(models.TallyManualDoneRequest{
		ShipmentID:         env.shipmentID,
		EntryKind:          tally.EntryKindInvoice,
		TallyVoucherNumber: "MAN/26-27/101",
		VoucherDate:        "16-12-2026",
		Note:               "  Entered manually by accounts  ",
	})
	if err != nil {
		t.Fatalf("MarkManualEntryDone INVOICE failed: %v", err)
	}
	if invRes.Invoice == nil || invRes.BOE != nil {
		t.Fatalf("expected Invoice log only, got inv=%+v boe=%+v", invRes.Invoice, invRes.BOE)
	}
	if invRes.Invoice.Status != "MANUAL_DONE" {
		t.Fatalf("expected status MANUAL_DONE, got %q", invRes.Invoice.Status)
	}
	if !strings.HasPrefix(invRes.Invoice.RemoteID, "MANUAL-") {
		t.Fatalf("expected RemoteID prefix MANUAL-, got %q", invRes.Invoice.RemoteID)
	}
	if invRes.Invoice.TallyVoucherNumber != "MAN/26-27/101" || invRes.Invoice.VoucherDate != "2026-12-16" {
		t.Fatalf("unexpected voucher number/date: %+v", invRes.Invoice)
	}
	if invRes.Invoice.Narration != "Entered manually by accounts" {
		t.Fatalf("unexpected narration %q", invRes.Invoice.Narration)
	}
	if invRes.Invoice.SourceHash == "" || invRes.Invoice.SourceSnapshotJSON == "" {
		t.Fatalf("expected SourceHash and SourceSnapshotJSON to be populated on reconciled shipment, got %+v", invRes.Invoice)
	}

	var invAuditCount int
	if err := env.db.QueryRow(`
		SELECT COUNT(*) FROM audit_logs
		WHERE table_name = 'tally_voucher_logs' AND row_id = ? AND action = 'INSERT'`,
		invRes.Invoice.ID,
	).Scan(&invAuditCount); err != nil || invAuditCount != 1 {
		t.Fatalf("expected 1 INSERT audit_logs row for manual INVOICE %s, got %d (err=%v)", invRes.Invoice.ID, invAuditCount, err)
	}
	var auditMeta string
	if err := env.db.QueryRow(`SELECT COALESCE(metadata, '') FROM audit_logs WHERE table_name = 'tally_voucher_logs' AND row_id = ? AND action = 'INSERT'`, invRes.Invoice.ID).Scan(&auditMeta); err != nil || !strings.Contains(auditMeta, "MARK_MANUAL_DONE") {
		t.Fatalf("expected MARK_MANUAL_DONE in audit metadata, got %q (err=%v)", auditMeta, err)
	}

	// Single-kind call on already MANUAL_DONE INVOICE must fail clearly
	if _, err := env.svc.MarkManualEntryDone(models.TallyManualDoneRequest{
		ShipmentID: env.shipmentID,
		EntryKind:  tally.EntryKindInvoice,
	}); err == nil {
		t.Fatalf("expected single-kind MarkManualEntryDone on already MANUAL_DONE INVOICE to fail")
	}

	// 2. Calling BOTH when INVOICE is already MANUAL_DONE skips INVOICE and marks BOE
	bothRes, err := env.svc.MarkManualEntryDone(models.TallyManualDoneRequest{
		ShipmentID:         env.shipmentID,
		EntryKind:          "BOTH",
		TallyVoucherNumber: "MAN/26-27/102",
		Note:               "BOE manual",
	})
	if err != nil {
		t.Fatalf("MarkManualEntryDone BOTH partial skip failed: %v", err)
	}
	if len(bothRes.Skipped) != 1 || bothRes.Skipped[0] != tally.EntryKindInvoice {
		t.Fatalf("expected Skipped=[INVOICE], got %+v", bothRes.Skipped)
	}
	if bothRes.Invoice != nil || bothRes.BOE == nil || bothRes.BOE.Status != "MANUAL_DONE" {
		t.Fatalf("expected BOE MANUAL_DONE and nil Invoice, got inv=%+v boe=%+v", bothRes.Invoice, bothRes.BOE)
	}

	// Also test BOTH when INVOICE is PUSHED -> skips INVOICE and marks BOE
	envPushed := setupTestEnv(t, "COMP-1")
	envPushed.configureDefaultSettingsAndMappings(srv.URL, true)
	if pushRes, pErr := envPushed.svc.PushVoucher(envPushed.defaultPushReq(tally.EntryKindInvoice)); pErr != nil || pushRes.Status != "PUSHED" {
		t.Fatalf("PushVoucher INVOICE failed: res=%+v err=%v", pushRes, pErr)
	}
	bothPushedRes, err := envPushed.svc.MarkManualEntryDone(models.TallyManualDoneRequest{
		ShipmentID: envPushed.shipmentID,
		EntryKind:  "BOTH",
	})
	if err != nil {
		t.Fatalf("MarkManualEntryDone BOTH after PUSHED failed: %v", err)
	}
	if len(bothPushedRes.Skipped) != 1 || bothPushedRes.Skipped[0] != tally.EntryKindInvoice || bothPushedRes.BOE == nil || bothPushedRes.BOE.Status != "MANUAL_DONE" {
		t.Fatalf("expected INVOICE skipped and BOE marked MANUAL_DONE, got %+v", bothPushedRes)
	}

	// 3. Calling BOTH when INVOICE is free and BOE is UNKNOWN fails atomically with 0 rows and 0 audit logs written
	envFail := setupTestEnv(t, "COMP-1")
	envFail.configureDefaultSettingsAndMappings(srv.URL, true)
	if _, err := envFail.db.Exec(`
		INSERT INTO tally_voucher_logs (
			id, shipment_id, entry_kind, voucher_type, voucher_date, total_amount_inr,
			primary_ref_no, narration, remote_id, status, request_xml, pushed_by, pushed_at
		) VALUES (
			'unknown-boe-log', ?, 'BOE', 'Import Purchases', '2026-12-16', 1000,
			'BE-1', 'test', 'IMPMGR-FAIL-BOE', 'UNKNOWN', '<ENVELOPE/>', 'admin', '2026-12-16T10:00:00Z'
		)`, envFail.shipmentID); err != nil {
		t.Fatalf("seed UNKNOWN BOE log: %v", err)
	}

	var beforeLogCount, beforeAuditCount int
	_ = envFail.db.QueryRow(`SELECT COUNT(*) FROM tally_voucher_logs`).Scan(&beforeLogCount)
	_ = envFail.db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE table_name = 'tally_voucher_logs'`).Scan(&beforeAuditCount)

	if _, err := envFail.svc.MarkManualEntryDone(models.TallyManualDoneRequest{
		ShipmentID: envFail.shipmentID,
		EntryKind:  "BOTH",
	}); err == nil {
		t.Fatalf("expected MarkManualEntryDone BOTH to fail when BOE is UNKNOWN")
	}

	var afterLogCount, afterAuditCount int
	_ = envFail.db.QueryRow(`SELECT COUNT(*) FROM tally_voucher_logs`).Scan(&afterLogCount)
	_ = envFail.db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE table_name = 'tally_voucher_logs'`).Scan(&afterAuditCount)
	if afterLogCount != beforeLogCount || afterAuditCount != beforeAuditCount {
		t.Fatalf("expected atomic rollback (logs %d->%d, audits %d->%d)", beforeLogCount, afterLogCount, beforeAuditCount, afterAuditCount)
	}
}

func TestMarkManualEntryDone_UnreconciledUndeliveredAndXMLExported(t *testing.T) {
	// Subcase A: undelivered, unlinked, unreconciled shipment (no BOE, no boe_calculations, no invoice lines, empty date/number)
	env := setupTestEnv(t, "COMP-1")
	mockCfg := newDefaultMockTally()
	srv := startMockTallyServer(t, mockCfg)
	env.configureDefaultSettingsAndMappings(srv.URL, true)

	shipSvc := shipment.NewService(env.db, env.sec, env.audit)
	bareShip, err := shipSvc.Create(models.ShipmentInput{
		SupplierID:      env.supplierID,
		InvoiceNumber:   "INV-BARE-001",
		InvoiceDate:     "2026-12-10",
		GoodsCategory:   "Raw Material",
		InvoiceValue:    5000,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
	})
	if err != nil {
		t.Fatalf("create bare shipment: %v", err)
	}

	res, err := env.svc.MarkManualEntryDone(models.TallyManualDoneRequest{
		ShipmentID: bareShip.ID,
		EntryKind:  tally.EntryKindInvoice,
	})
	if err != nil {
		t.Fatalf("MarkManualEntryDone on bare undelivered/unreconciled shipment failed: %v", err)
	}
	if res.Invoice == nil || res.Invoice.Status != "MANUAL_DONE" {
		t.Fatalf("expected MANUAL_DONE invoice log, got %+v", res.Invoice)
	}
	if res.Invoice.SourceHash != "" || res.Invoice.SourceSnapshotJSON != "" {
		t.Fatalf("expected empty source_hash/snapshot on unreconciled shipment, got hash=%q snap=%q", res.Invoice.SourceHash, res.Invoice.SourceSnapshotJSON)
	}
	if res.Invoice.VoucherDate != "" || res.Invoice.TallyVoucherNumber != "" {
		t.Fatalf("expected empty voucher date and number, got date=%q no=%q", res.Invoice.VoucherDate, res.Invoice.TallyVoucherNumber)
	}

	rows, err := env.svc.ListEligibleShipments(bareShip.InvoiceNumber)
	if err != nil || len(rows) != 1 {
		t.Fatalf("expected bare shipment with MANUAL_DONE to appear in ListEligibleShipments, got len=%d err=%v", len(rows), err)
	}
	if rows[0].InvoiceStatus != "MANUAL_DONE" || rows[0].ChangedAfterPush {
		t.Fatalf("expected InvoiceStatus=MANUAL_DONE and ChangedAfterPush=false, got %+v", rows[0])
	}

	// Subcase B: XML_EXPORTED exists -> MarkManualEntryDone succeeds, preserves XML_EXPORTED, and ListEligibleShipments ranks MANUAL_DONE first
	envXML := setupTestEnv(t, "COMP-1")
	envXML.configureDefaultSettingsAndMappings(srv.URL, true)

	xmlRes, err := envXML.svc.ExportVoucherXML(envXML.defaultPushReq(tally.EntryKindInvoice))
	if err != nil {
		t.Fatalf("ExportVoucherXML failed: %v", err)
	}
	manualRes, err := envXML.svc.MarkManualEntryDone(models.TallyManualDoneRequest{
		ShipmentID:         envXML.shipmentID,
		EntryKind:          tally.EntryKindInvoice,
		TallyVoucherNumber: "MAN-OVER-XML",
	})
	if err != nil {
		t.Fatalf("MarkManualEntryDone after XML_EXPORTED failed: %v", err)
	}

	var xmlStatus string
	if err := envXML.db.QueryRow(`SELECT status FROM tally_voucher_logs WHERE id = ?`, xmlRes.LogID).Scan(&xmlStatus); err != nil || xmlStatus != "XML_EXPORTED" {
		t.Fatalf("expected XML_EXPORTED row %s preserved, got %q (err=%v)", xmlRes.LogID, xmlStatus, err)
	}

	xmlQueueRows, err := envXML.svc.ListEligibleShipments("")
	if err != nil || len(xmlQueueRows) != 1 {
		t.Fatalf("ListEligibleShipments failed: len=%d err=%v", len(xmlQueueRows), err)
	}
	if xmlQueueRows[0].InvoiceStatus != "MANUAL_DONE" || xmlQueueRows[0].InvoiceLogID != manualRes.Invoice.ID {
		t.Fatalf("expected MANUAL_DONE ranked ahead of XML_EXPORTED, got status=%q logId=%q", xmlQueueRows[0].InvoiceStatus, xmlQueueRows[0].InvoiceLogID)
	}
}

func TestManualDone_LocksPushXMLVerifyAndUnlocksOnUndo(t *testing.T) {
	env := setupTestEnv(t, "COMP-1")
	mockCfg := newDefaultMockTally()
	srv := startMockTallyServer(t, mockCfg)
	env.configureDefaultSettingsAndMappings(srv.URL, true)

	// Mark INVOICE manually done
	manRes, err := env.svc.MarkManualEntryDone(models.TallyManualDoneRequest{
		ShipmentID:         env.shipmentID,
		EntryKind:          tally.EntryKindInvoice,
		TallyVoucherNumber: "MAN/999",
		Note:               "Entered in Tally",
	})
	if err != nil {
		t.Fatalf("MarkManualEntryDone failed: %v", err)
	}
	manualLogID := manRes.Invoice.ID

	// ExportVoucherXML blocked by Check 1
	req := env.defaultPushReq(tally.EntryKindInvoice)
	if _, xmlErr := env.svc.ExportVoucherXML(req); xmlErr == nil ||
		!strings.Contains(xmlErr.Error(), "marked done manually") ||
		!strings.Contains(xmlErr.Error(), "Undo Manual Done") {
		t.Fatalf("expected ExportVoucherXML blocked with manual-done message, got %v", xmlErr)
	}

	// PushVoucher blocked by Check 1
	pushRes, pushErr := env.svc.PushVoucher(req)
	if pushErr == nil || pushRes.Status != "BLOCKED" ||
		!strings.Contains(pushRes.Message, "marked done manually") ||
		!strings.Contains(pushRes.Message, "Undo Manual Done") {
		t.Fatalf("expected PushVoucher BLOCKED with manual-done message, got res=%+v err=%v", pushRes, pushErr)
	}
	if mockCfg.importCalls != 0 {
		t.Fatalf("expected 0 Tally Import Data calls while MANUAL_DONE, got %d", mockCfg.importCalls)
	}

	// VerifyPushStatus rejects MANUAL_DONE
	if _, verErr := env.svc.VerifyPushStatus(manualLogID); verErr == nil ||
		!strings.Contains(verErr.Error(), "manual entries are not verified against Tally") {
		t.Fatalf("expected VerifyPushStatus to reject MANUAL_DONE, got %v", verErr)
	}

	// UndoManualEntryDone rejects blank reason
	if undoErr := env.svc.UndoManualEntryDone(manualLogID, "   "); undoErr == nil {
		t.Fatalf("expected UndoManualEntryDone with blank reason to fail")
	}

	// Push BOE live -> PUSHED, then verify UndoManualEntryDone rejects non-MANUAL_DONE row
	boePushRes, err := env.svc.PushVoucher(env.defaultPushReq(tally.EntryKindBOE))
	if err != nil || boePushRes.Status != "PUSHED" {
		t.Fatalf("PushVoucher BOE failed: res=%+v err=%v", boePushRes, err)
	}
	if undoErr := env.svc.UndoManualEntryDone(boePushRes.LogID, "reason"); undoErr == nil {
		t.Fatalf("expected UndoManualEntryDone on PUSHED log to fail")
	}

	// Close mock server to prove UndoManualEntryDone works with zero Tally connectivity
	srv.Close()
	if err := env.svc.UndoManualEntryDone(manualLogID, "Entered wrong invoice"); err != nil {
		t.Fatalf("UndoManualEntryDone failed without Tally connectivity: %v", err)
	}

	// Status transitioned to RESET with audit log
	var status, resetReason, resetBy string
	if err := env.db.QueryRow(`SELECT status, reset_reason, reset_by FROM tally_voucher_logs WHERE id = ?`, manualLogID).Scan(&status, &resetReason, &resetBy); err != nil {
		t.Fatalf("query undone log: %v", err)
	}
	if status != "RESET" || resetReason != "Entered wrong invoice" || resetBy != "admin" {
		t.Fatalf("unexpected undone log state: status=%q reason=%q by=%q", status, resetReason, resetBy)
	}
	var undoAuditMeta string
	if err := env.db.QueryRow(`SELECT COALESCE(metadata, '') FROM audit_logs WHERE table_name = 'tally_voucher_logs' AND row_id = ? AND action = 'UPDATE' ORDER BY rowid DESC LIMIT 1`, manualLogID).Scan(&undoAuditMeta); err != nil || !strings.Contains(undoAuditMeta, "UNDO_MANUAL_DONE") {
		t.Fatalf("expected UNDO_MANUAL_DONE in audit_logs metadata, got %q (err=%v)", undoAuditMeta, err)
	}

	// ExportVoucherXML and PushVoucher work again after undo (restart a live mock server for PushVoucher)
	srv2 := startMockTallyServer(t, mockCfg)
	env.configureDefaultSettingsAndMappings(srv2.URL, true)

	if xmlRes, xmlErr := env.svc.ExportVoucherXML(req); xmlErr != nil || xmlRes.XMLContent == "" {
		t.Fatalf("expected ExportVoucherXML to succeed after undo, got res=%+v err=%v", xmlRes, xmlErr)
	}
	if pushOK, pErr := env.svc.PushVoucher(req); pErr != nil || pushOK.Status != "PUSHED" {
		t.Fatalf("expected PushVoucher to succeed after undo, got res=%+v err=%v", pushOK, pErr)
	}
}

func TestManualDone_DriftDetectionAfterSourceChange(t *testing.T) {
	env := setupTestEnv(t, "COMP-1")
	mockCfg := newDefaultMockTally()
	srv := startMockTallyServer(t, mockCfg)
	env.configureDefaultSettingsAndMappings(srv.URL, true)

	manRes, err := env.svc.MarkManualEntryDone(models.TallyManualDoneRequest{
		ShipmentID:         env.shipmentID,
		EntryKind:          tally.EntryKindBOE,
		TallyVoucherNumber: "MAN-BOE-1",
	})
	if err != nil {
		t.Fatalf("MarkManualEntryDone BOE failed: %v", err)
	}
	if manRes.BOE == nil || manRes.BOE.SourceHash == "" {
		t.Fatalf("expected BOE MANUAL_DONE log with populated source_hash, got %+v", manRes.BOE)
	}

	// Mutate boe_calculations IGSTTotal & CustomsDutyTotal
	var resJSON string
	if err := env.db.QueryRow(`SELECT calculation_result_json FROM boe_calculations WHERE id = ?`, env.boeCalcID).Scan(&resJSON); err != nil {
		t.Fatalf("read calculation_result_json: %v", err)
	}
	var calcRes models.BOECalculationResult
	if err := json.Unmarshal([]byte(resJSON), &calcRes); err != nil {
		t.Fatalf("unmarshal calculation_result_json: %v", err)
	}
	calcRes.IGSTTotal += 5000
	calcRes.CustomsDutyTotal += 5000
	mutatedBytes, _ := json.Marshal(calcRes)
	if _, err := env.db.Exec(`UPDATE boe_calculations SET calculation_result_json = ? WHERE id = ?`, string(mutatedBytes), env.boeCalcID); err != nil {
		t.Fatalf("mutate boe_calculations: %v", err)
	}

	rows, err := env.svc.ListEligibleShipments("")
	if err != nil || len(rows) != 1 {
		t.Fatalf("ListEligibleShipments failed: len=%d err=%v", len(rows), err)
	}
	if !rows[0].ChangedAfterPush || !rows[0].BOEChangedAfterPush || len(rows[0].DriftDiffs) == 0 {
		t.Fatalf("expected ChangedAfterPush=true, BOEChangedAfterPush=true, and non-empty DriftDiffs, got %+v", rows[0])
	}
}

func TestShipmentSafety_DisableCheck5AndCheck6Toggles(t *testing.T) {
	env := setupTestEnv(t, "COMP-1")
	mockCfg := newDefaultMockTally()
	srv := startMockTallyServer(t, mockCfg)
	env.configureDefaultSettingsAndMappings(srv.URL, true)

	_, err := env.svc.SaveSettings(models.TallySettingsInput{
		ServerURL:                 srv.URL,
		TallyCompanyName:          "Test Import Company",
		TallyCompanyGUID:          "guid-abc-123",
		TallyLockDate:             "2026-03-31",
		InvoiceVoucherType:        "Purchase",
		BOEVoucherType:            "Import Purchases",
		DefaultPurchaseLedger:     "Raw Materials - Imported",
		IGSTLedger:                "IGST Receivable (IMPORT)",
		CustomsDutyLedger:         "Customs Duty Paid(Raw Matl)",
		CustomsAdvanceLedger:      "Customs Duty Advance",
		InvoiceSupplierRefType:    "New Ref",
		BOEAdvanceRefType:         "New Ref",
		ReadTimeoutSec:            2,
		WriteTimeoutSec:           2,
		LivePushEnabled:           true,
		RequireDeliveryForPush:    false,
		AIFirewallStrictBlock:     true,
		LiveDuplicateCheckEnabled: false,
		AIFirewallEnabled:         false,
	})
	if err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	rep, err := env.svc.RunSafetyCheck(env.defaultPushReq(tally.EntryKindInvoice))
	if err != nil {
		t.Fatalf("RunSafetyCheck: %v", err)
	}
	if !rep.CanPush {
		t.Fatalf("expected CanPush=true when Check 5 & Check 6 are disabled, got blocking=%v", rep.BlockingReasons)
	}

	var chk5, chk6 models.TallySafetyCheck
	for _, c := range rep.Checks {
		if c.ID == "live_duplicate_check" {
			chk5 = c
		}
		if c.ID == "ai_compliance_firewall" {
			chk6 = c
		}
	}
	if chk5.Status != "SKIPPED" || !chk5.Passed {
		t.Fatalf("expected Check 5 SKIPPED+Passed, got %+v", chk5)
	}
	if chk6.Status != "SKIPPED" || !chk6.Passed {
		t.Fatalf("expected Check 6 SKIPPED+Passed, got %+v", chk6)
	}
}
