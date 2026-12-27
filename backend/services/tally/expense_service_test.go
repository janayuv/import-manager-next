package tally_test

import (
	"context"
	"database/sql"
	"encoding/xml"
	"fmt"
	"io"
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
	"github.com/janayuv/import-manager-next/backend/services/expenses"
	"github.com/janayuv/import-manager-next/backend/services/security"
	"github.com/janayuv/import-manager-next/backend/services/shipment"
	"github.com/janayuv/import-manager-next/backend/services/supplier"
	"github.com/janayuv/import-manager-next/backend/services/tally"
)

type expenseTestEnv struct {
	t        *testing.T
	db       *sql.DB
	mgr      *connection.Manager
	audit    *audit.Service
	sec      *security.Service
	expSvc   *expenses.Service
	shipSvc  *shipment.Service
	supSvc   *supplier.Service
	boeSvc   *boe.Service
	svc      *tally.Service

	supplierID string
	shipmentID string
	boeID      string

	providerDirectID string
	providerVendorID string
	providerCHAID    string
	etWarehouseID    string
	etLCLID          string
	etFreightAirID   string
}

func setupExpenseTestEnv(t *testing.T, companyID string) *expenseTestEnv {
	t.Helper()
	tmp := t.TempDir()
	mgr, err := connection.OpenEncrypted(filepath.Join(tmp, "tally_exp_test.db"), "test-key-32-chars-minimum-123456")
	if err != nil {
		t.Fatalf("open encrypted db: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })

	db := mgr.DB()
	if _, err := migrations.Run(context.Background(), db, "2.16.0", nil); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	auditSvc := audit.NewService(db)
	secSvc := security.NewService(db, false, auditSvc)
	if _, err := secSvc.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("complete admin setup: %v", err)
	}

	supSvc := supplier.NewService(db, secSvc, auditSvc)
	sup, err := supSvc.Create(models.SupplierInput{
		SupplierName: "INZI Controls Korea",
		ShortName:    "INZI KOREA",
		Country:      "Korea",
		Email:        "sales@inzi.test",
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}

	boeSvc := boe.NewService(db, secSvc, auditSvc, tmp)
	be, err := boeSvc.Create(models.BOEDetailInput{
		BENumber:             "4808561",
		BEDate:               "2026-10-10",
		Location:             "INMAA4",
		TotalAssessmentValue: 500000,
		DutyAmount:           100000,
		BOEStage:             "FINAL_COPY",
	})
	if err != nil {
		t.Fatalf("create BOE: %v", err)
	}

	shipSvc := shipment.NewService(db, secSvc, auditSvc)
	sh, err := shipSvc.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "SHP-99",
		InvoiceDate:     "2026-10-01",
		GoodsCategory:   "Raw Material",
		InvoiceValue:    10000,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		ShipmentMode:    "LCL",
		BOEID:           be.ID,
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}

	expSvc := expenses.NewService(db, secSvc, auditSvc, tmp)

	spDirect, err := expSvc.CreateServiceProvider(models.ServiceProviderInput{
		Name:  "CU Global Logistics",
		GSTIN: "29AAACC1234F1Z4",
		State: "Karnataka",
	})
	if err != nil {
		t.Fatalf("create spDirect: %v", err)
	}
	spVendor, err := expSvc.CreateServiceProvider(models.ServiceProviderInput{
		Name:  "Ennore Cargo",
		GSTIN: "33AAACE1234F1ZD",
		State: "Tamil Nadu",
	})
	if err != nil {
		t.Fatalf("create spVendor: %v", err)
	}
	spCHA, err := expSvc.CreateServiceProvider(models.ServiceProviderInput{
		Name:  "MANTHRA SHIPPING",
		GSTIN: "33AAACM1234F1Z5",
		State: "Tamil Nadu",
	})
	if err != nil {
		t.Fatalf("create spCHA: %v", err)
	}

	etWH, err := expSvc.CreateExpenseType(models.ExpenseTypeInput{
		Name:              "Warehouse Charges",
		DefaultCGSTRateBP: 900,
		DefaultSGSTRateBP: 900,
		DefaultTDSRateBP:  200,
		IsActive:          true,
	})
	if err != nil {
		t.Fatalf("create etWH: %v", err)
	}
	etLCL, err := expSvc.CreateExpenseType(models.ExpenseTypeInput{
		Name:              "LCL Charges",
		DefaultCGSTRateBP: 900,
		DefaultSGSTRateBP: 900,
		DefaultTDSRateBP:  200,
		IsActive:          true,
	})
	if err != nil {
		t.Fatalf("create etLCL: %v", err)
	}
	etAir, err := expSvc.CreateExpenseType(models.ExpenseTypeInput{
		Name:              "Air Freight",
		DefaultCGSTRateBP: 900,
		DefaultSGSTRateBP: 900,
		DefaultTDSRateBP:  200,
		IsActive:          true,
	})
	if err != nil {
		t.Fatalf("create etAir: %v", err)
	}

	boeEntrySvc := boe_entry.NewService(db, secSvc, auditSvc)
	tallySvc := tally.NewService(db, boeEntrySvc, secSvc, auditSvc, func() string { return companyID })

	return &expenseTestEnv{
		t:                t,
		db:               db,
		mgr:              mgr,
		audit:            auditSvc,
		sec:              secSvc,
		expSvc:           expSvc,
		shipSvc:          shipSvc,
		supSvc:           supSvc,
		boeSvc:           boeSvc,
		svc:              tallySvc,
		supplierID:       sup.ID,
		shipmentID:       sh.ID,
		boeID:            be.ID,
		providerDirectID: spDirect.ID,
		providerVendorID: spVendor.ID,
		providerCHAID:    spCHA.ID,
		etWarehouseID:    etWH.ID,
		etLCLID:          etLCL.ID,
		etFreightAirID:   etAir.ID,
	}
}

func (e *expenseTestEnv) configureExpenseDefaults(serverURL string, livePush bool) {
	e.t.Helper()
	_, err := e.svc.SaveSettings(models.TallySettingsInput{
		ServerURL:                 serverURL,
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
		LivePushEnabled:           livePush,
		RequireDeliveryForPush:    false,
		LiveDuplicateCheckEnabled: true,
		AIFirewallEnabled:         true,
		ExpenseVoucherType:        "Expenses Journal",
		ExpenseCGSTLedger:         "CGST Receivable",
		ExpenseSGSTLedger:         "SGST Receivable",
		ExpenseIGSTLedger:         "IGST Receivable",
		ExpenseTDSLedger:          "TDS - Contract",
		ExpenseRoundOffLedger:     "Round Off",
		ExpenseDefaultVoucherDate: "TODAY",
		ExpenseLineRefSource:      "AUTO",
	})
	if err != nil {
		e.t.Fatalf("SaveSettings: %v", err)
	}

	_, err = e.svc.SaveExpenseMappings(models.TallyExpenseMappingsInput{
		ServiceProviderMappings: []models.TallyServiceProviderMappingInput{
			{ServiceProviderID: e.providerDirectID, TallyLedgerName: "CU Global Logistics", LineRefSource: "INHERIT"},
			{ServiceProviderID: e.providerVendorID, TallyLedgerName: "Ennore Cargo", LineRefSource: "INHERIT"},
			{ServiceProviderID: e.providerCHAID, TallyLedgerName: "MANTHRA SHIPPING", LineRefSource: "INHERIT"},
		},
		ExpenseTypeMappings: []models.TallyExpenseTypeMappingInput{
			{ExpenseTypeID: e.etWarehouseID, ShipmentMode: "", TallyExpenseLedger: "Warehouse Charges-General", NarrationLabel: "Warehouse Charges"},
			{ExpenseTypeID: e.etWarehouseID, ShipmentMode: "LCL", TallyExpenseLedger: "Warehouse Charges-LCL", NarrationLabel: "LCL Warehouse Charges"},
			{ExpenseTypeID: e.etLCLID, ShipmentMode: "", TallyExpenseLedger: "LCL Charges", NarrationLabel: "LCL Charges"},
			{ExpenseTypeID: e.etFreightAirID, ShipmentMode: "Air", TallyExpenseLedger: "Freight & Transport - Import Air", NarrationLabel: "Air Freight Charges"},
		},
	})
	if err != nil {
		e.t.Fatalf("SaveExpenseMappings: %v", err)
	}
}

type mockExpenseTallyConfig struct {
	mu                 sync.Mutex
	companiesXML       string
	ledgersXML         string
	voucherTypesXML    string
	pendingBillsByLdg   map[string]string
	journalVouchersXML  string
	existingVouchers    string
	importResponseFn    func(body string) string
	importDelay         time.Duration
	pendingBillsCalls   int
	journalFetchCalls   int
	lastJournalFetchReq string
	importCalls         int
}

func newDefaultExpenseMockTally() *mockExpenseTallyConfig {
	return &mockExpenseTallyConfig{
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
			<LEDGER NAME="CU Global Logistics"><NAME>CU Global Logistics</NAME><PARENT>Creditors- Expenses</PARENT><ISBILLWISEON>Yes</ISBILLWISEON></LEDGER>
			<LEDGER NAME="Ennore Cargo"><NAME>Ennore Cargo</NAME><PARENT>Creditors- Expenses</PARENT><ISBILLWISEON>Yes</ISBILLWISEON></LEDGER>
			<LEDGER NAME="MANTHRA SHIPPING"><NAME>MANTHRA SHIPPING</NAME><PARENT>Creditors- Expenses</PARENT><ISBILLWISEON>Yes</ISBILLWISEON></LEDGER>
			<LEDGER NAME="YASUDA LOGISTICS"><NAME>YASUDA LOGISTICS</NAME><PARENT>Creditors- Expenses</PARENT><ISBILLWISEON>Yes</ISBILLWISEON></LEDGER>
			<LEDGER NAME="Warehouse Charges-General"><NAME>Warehouse Charges-General</NAME><PARENT>Direct Expenses</PARENT><ISBILLWISEON>No</ISBILLWISEON></LEDGER>
			<LEDGER NAME="Warehouse Charges-LCL"><NAME>Warehouse Charges-LCL</NAME><PARENT>Direct Expenses</PARENT><ISBILLWISEON>Yes</ISBILLWISEON></LEDGER>
			<LEDGER NAME="LCL Charges"><NAME>LCL Charges</NAME><PARENT>Direct Expenses</PARENT><ISBILLWISEON>Yes</ISBILLWISEON></LEDGER>
			<LEDGER NAME="Freight &amp; Transport - Import Air"><NAME>Freight &amp; Transport - Import Air</NAME><PARENT>Direct Expenses</PARENT><ISBILLWISEON>Yes</ISBILLWISEON></LEDGER>
			<LEDGER NAME="CGST Receivable"><NAME>CGST Receivable</NAME><PARENT>Duties &amp; Taxes</PARENT><ISBILLWISEON>Yes</ISBILLWISEON></LEDGER>
			<LEDGER NAME="SGST Receivable"><NAME>SGST Receivable</NAME><PARENT>Duties &amp; Taxes</PARENT><ISBILLWISEON>Yes</ISBILLWISEON></LEDGER>
			<LEDGER NAME="IGST Receivable"><NAME>IGST Receivable</NAME><PARENT>Duties &amp; Taxes</PARENT><ISBILLWISEON>Yes</ISBILLWISEON></LEDGER>
			<LEDGER NAME="TDS - Contract"><NAME>TDS - Contract</NAME><PARENT>Duties &amp; Taxes</PARENT><ISBILLWISEON>No</ISBILLWISEON></LEDGER>
			<LEDGER NAME="Round Off"><NAME>Round Off</NAME><PARENT>Indirect Expenses</PARENT><ISBILLWISEON>No</ISBILLWISEON></LEDGER>
		</COLLECTION></DATA></BODY></ENVELOPE>`,
		voucherTypesXML: `<ENVELOPE><BODY><DATA><COLLECTION>
			<VOUCHERTYPE NAME="Journal"><NAME>Journal</NAME><PARENT>Journal</PARENT><NUMBERINGMETHOD>Automatic</NUMBERINGMETHOD></VOUCHERTYPE>
			<VOUCHERTYPE NAME="Expenses Journal"><NAME>Expenses Journal</NAME><PARENT>Journal</PARENT><NUMBERINGMETHOD>Automatic (Manual Override)</NUMBERINGMETHOD></VOUCHERTYPE>
		</COLLECTION></DATA></BODY></ENVELOPE>`,
		pendingBillsByLdg:  make(map[string]string),
		journalVouchersXML: `<ENVELOPE><BODY><DATA><COLLECTION></COLLECTION></DATA></BODY></ENVELOPE>`,
		existingVouchers:   `<ENVELOPE><BODY><DATA><COLLECTION></COLLECTION></DATA></BODY></ENVELOPE>`,
		importResponseFn: func(body string) string {
			return `<RESPONSE><CREATED>1</CREATED><ALTERED>0</ALTERED><ERRORS>0</ERRORS><LASTVCHID>9501</LASTVCHID><VCHNUMBER>EXP/26-27/001</VCHNUMBER></RESPONSE>`
		},
	}
}

func startMockExpenseTallyServer(t *testing.T, cfg *mockExpenseTallyConfig) *httptest.Server {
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
			cfg.pendingBillsCalls++
			resp := `<ENVELOPE><BODY><DATA><COLLECTION></COLLECTION></DATA></BODY></ENVELOPE>`
			for ldg, xmlBody := range cfg.pendingBillsByLdg {
				if strings.Contains(strings.ToLower(body), strings.ToLower(ldg)) {
					resp = xmlBody
					break
				}
			}
			cfg.mu.Unlock()
			_, _ = w.Write([]byte(resp))
		case strings.Contains(body, "ImpMgrJournalVouchers"):
			cfg.mu.Lock()
			cfg.journalFetchCalls++
			cfg.lastJournalFetchReq = body
			resp := cfg.journalVouchersXML
			cfg.mu.Unlock()
			_, _ = w.Write([]byte(resp))
		case strings.Contains(body, "ImpMgrExistingVouchers"):
			cfg.mu.Lock()
			resp := cfg.existingVouchers
			cfg.mu.Unlock()
			_, _ = w.Write([]byte(resp))
		case strings.Contains(body, "Import Data"):
			cfg.mu.Lock()
			cfg.importCalls++
			delay := cfg.importDelay
			fn := cfg.importResponseFn
			cfg.mu.Unlock()
			if delay > 0 {
				time.Sleep(delay)
			}
			resp := `<RESPONSE><CREATED>1</CREATED><ALTERED>0</ALTERED><ERRORS>0</ERRORS><LASTVCHID>9501</LASTVCHID><VCHNUMBER>EXP/26-27/001</VCHNUMBER></RESPONSE>`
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

func (e *expenseTestEnv) createCHAInvoice(invNo, invDate, chaNo, chaDate string, basePaise int64) models.ExpenseInvoice {
	e.t.Helper()
	inv, err := e.expSvc.CreateExpenseInvoice(models.ExpenseInvoiceRequest{
		ShipmentID:              e.shipmentID,
		ServiceProviderID:       e.providerVendorID,
		InvoiceNo:               invNo,
		InvoiceDate:             invDate,
		Currency:                "INR",
		IsPaidByClearingAgent:   true,
		ClearingAgentID:         e.providerCHAID,
		CHAReimburseInvoiceNo:   chaNo,
		CHAReimburseInvoiceDate: chaDate,
		Lines: []models.ExpenseLineInput{
			{
				ExpenseTypeID: e.etWarehouseID,
				AmountPaise:   basePaise,
				CGSTRateBP:    900,
				SGSTRateBP:    900,
				TDSRateBP:     200,
			},
		},
	})
	if err != nil {
		e.t.Fatalf("CreateExpenseInvoice(%s): %v", invNo, err)
	}
	return inv
}

func (e *expenseTestEnv) createDirectInvoice(providerID, invNo, invDate string, basePaise int64, igst bool) models.ExpenseInvoice {
	e.t.Helper()
	line := models.ExpenseLineInput{
		ExpenseTypeID: e.etLCLID,
		AmountPaise:   basePaise,
		TDSRateBP:     200,
	}
	if igst {
		line.IGSTRateBP = 1800
	} else {
		line.CGSTRateBP = 900
		line.SGSTRateBP = 900
	}
	inv, err := e.expSvc.CreateExpenseInvoice(models.ExpenseInvoiceRequest{
		ShipmentID:        e.shipmentID,
		ServiceProviderID: providerID,
		InvoiceNo:         invNo,
		InvoiceDate:       invDate,
		Currency:          "INR",
		Lines:             []models.ExpenseLineInput{line},
	})
	if err != nil {
		e.t.Fatalf("CreateExpenseInvoice(%s): %v", invNo, err)
	}
	return inv
}

func TestExpenseSafety_Check1OfflineVsLiveCHA(t *testing.T) {
	env := setupExpenseTestEnv(t, "COMP-1")
	mockCfg := newDefaultExpenseMockTally()
	srv := startMockExpenseTallyServer(t, mockCfg)
	env.configureExpenseDefaults(srv.URL, true)

	inv := env.createCHAInvoice("I24SL1126/071705", "2026-11-19", "482A", "2026-11-23", 4567100)

	// 1. No EXPENSE_BILL log -> EXPENSE_CHA_REIMB blocked in both offline XML export and live safety check
	chaReq := models.TallyExpensePushRequest{
		ExpenseInvoiceID: inv.ID,
		EntryKind:        tally.EntryKindExpenseCHAReimb,
		VoucherDate:      "2026-11-25",
	}
	if _, err := env.svc.ExportExpenseVoucherXML(chaReq); err == nil {
		t.Fatalf("expected ExportExpenseVoucherXML(CHA) to block when EXPENSE_BILL has no log")
	}
	repNoBill, err := env.svc.RunExpenseSafetyCheck(chaReq)
	if err != nil {
		t.Fatalf("RunExpenseSafetyCheck: %v", err)
	}
	if repNoBill.CanPush || repNoBill.CanExportXML {
		t.Fatalf("expected CanPush=false and CanExportXML=false when EXPENSE_BILL has no log, got %+v", repNoBill)
	}

	// 2. Export EXPENSE_BILL XML -> status XML_EXPORTED
	billReq := models.TallyExpensePushRequest{
		ExpenseInvoiceID: inv.ID,
		EntryKind:        tally.EntryKindExpenseBill,
		VoucherDate:      "2026-11-25",
	}
	billXMLRes, err := env.svc.ExportExpenseVoucherXML(billReq)
	if err != nil || billXMLRes.XMLContent == "" {
		t.Fatalf("ExportExpenseVoucherXML(BILL) failed: %v", err)
	}

	// 3. With EXPENSE_BILL in XML_EXPORTED:
	//    - Live safety check (offlineOnly=false) MUST still block EXPENSE_CHA_REIMB!
	repLiveXMLBill, err := env.svc.RunExpenseSafetyCheck(chaReq)
	if err != nil {
		t.Fatalf("RunExpenseSafetyCheck after XML export: %v", err)
	}
	if repLiveXMLBill.CanPush {
		t.Fatalf("expected CanPush=false while EXPENSE_BILL is only XML_EXPORTED, got %+v", repLiveXMLBill)
	}
	//    - Offline XML export (offlineOnly=true) MUST succeed with a non-blocking ordering warning!
	chaXMLRes, err := env.svc.ExportExpenseVoucherXML(chaReq)
	if err != nil {
		t.Fatalf("expected ExportExpenseVoucherXML(CHA) to succeed when EXPENSE_BILL is XML_EXPORTED, got %v", err)
	}
	if len(chaXMLRes.SafetyReport.Warnings) == 0 {
		t.Fatalf("expected ordering warning when exporting CHA XML while BILL is XML_EXPORTED")
	}

	// 4. Push EXPENSE_BILL live (or MarkExpenseManualDone) -> now Check 1 allows CHA, UNLESS CHAVoucherDate < BillVoucherDate
	mockCfg.mu.Lock()
	mockCfg.pendingBillsByLdg["Ennore Cargo"] = `<ENVELOPE><BODY><DATA><COLLECTION>
		<BILL NAME="I24SL1126/071705/19.11.26"><NAME>I24SL1126/071705/19.11.26</NAME><PARENT>Ennore Cargo</PARENT><BILLDATE>20261125</BILLDATE><CLOSINGBALANCE>53891.00 Cr</CLOSINGBALANCE></BILL>
		<BILL NAME="I24SL1126/071705/19.11.26/TDS"><NAME>I24SL1126/071705/19.11.26/TDS</NAME><PARENT>Ennore Cargo</PARENT><BILLDATE>20261125</BILLDATE><CLOSINGBALANCE>913.00 Dr</CLOSINGBALANCE></BILL>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	if _, err := env.svc.MarkExpenseManualDone(models.TallyExpenseManualDoneRequest{
		ExpenseInvoiceID:   inv.ID,
		EntryKind:          tally.EntryKindExpenseBill,
		TallyVoucherNumber: "431",
		VoucherDate:        "2026-11-25",
	}); err != nil {
		t.Fatalf("MarkExpenseManualDone(BILL) failed: %v", err)
	}

	// CHAVoucherDate (2026-11-24) < BillVoucherDate (2026-11-25) MUST block!
	earlyCHAReq := chaReq
	earlyCHAReq.VoucherDate = "2026-11-24"
	earlyRep, err := env.svc.RunExpenseSafetyCheck(earlyCHAReq)
	if err != nil {
		t.Fatalf("RunExpenseSafetyCheck(earlyCHA): %v", err)
	}
	if earlyRep.CanPush || earlyRep.CanExportXML {
		t.Fatalf("expected CHAVoucherDate < BillVoucherDate to block both live and XML export, got %+v", earlyRep)
	}

	// Same date (2026-11-25 >= 2026-11-25) passes!
	okRep, err := env.svc.RunExpenseSafetyCheck(chaReq)
	if err != nil {
		t.Fatalf("RunExpenseSafetyCheck(validCHA): %v", err)
	}
	if !okRep.CanPush {
		t.Fatalf("expected valid CHA after MANUAL_DONE BILL to pass, got blocking=%v", okRep.BlockingReasons)
	}
}

func TestExpenseSafety_Check4PurposeSettleVsAddVsNew(t *testing.T) {
	env := setupExpenseTestEnv(t, "COMP-1")
	mockCfg := newDefaultExpenseMockTally()
	srv := startMockExpenseTallyServer(t, mockCfg)
	env.configureExpenseDefaults(srv.URL, true)

	// 1. NEW blocks when same-side Cr bill already exists on Vendor in FetchPendingBills
	directInv := env.createDirectInvoice(env.providerDirectID, "V-NEW-DUP", "2026-10-15", 1000000, true)
	mockCfg.mu.Lock()
	mockCfg.pendingBillsByLdg["CU Global Logistics"] = `<ENVELOPE><BODY><DATA><COLLECTION>
		<BILL NAME="V-NEW-DUP/15.10.26"><NAME>V-NEW-DUP/15.10.26</NAME><PARENT>CU Global Logistics</PARENT><BILLDATE>20261015</BILLDATE><CLOSINGBALANCE>11800.00 Cr</CLOSINGBALANCE></BILL>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	repNewDup, err := env.svc.RunExpenseSafetyCheck(models.TallyExpensePushRequest{
		ExpenseInvoiceID: directInv.ID,
		EntryKind:        tally.EntryKindExpenseBill,
		VoucherDate:      "2026-10-16",
	})
	if err != nil {
		t.Fatalf("RunExpenseSafetyCheck(NEW dup): %v", err)
	}
	if repNewDup.CanPush {
		t.Fatalf("expected NEW same-side bill in Tally to block, got CanPush=true")
	}

	// 2. SETTLE requires opposite-side pending bill with |pending| >= amount
	chaInv := env.createCHAInvoice("MAAGILI260900290", "2026-09-15", "377A", "2026-10-14", 1682700)
	if _, err := env.svc.MarkExpenseManualDone(models.TallyExpenseManualDoneRequest{
		ExpenseInvoiceID:   chaInv.ID,
		EntryKind:          tally.EntryKindExpenseBill,
		TallyVoucherNumber: "232",
		VoucherDate:        "2026-10-16",
	}); err != nil {
		t.Fatalf("MarkExpenseManualDone(BILL): %v", err)
	}

	// 2a. Insufficient vendor pending balance (10,000 < 19,855) -> BLOCKED!
	mockCfg.mu.Lock()
	mockCfg.pendingBillsByLdg["Ennore Cargo"] = `<ENVELOPE><BODY><DATA><COLLECTION>
		<BILL NAME="MAAGILI260900290/15.09.26"><NAME>MAAGILI260900290/15.09.26</NAME><PARENT>Ennore Cargo</PARENT><BILLDATE>20261016</BILLDATE><CLOSINGBALANCE>10000.00 Cr</CLOSINGBALANCE></BILL>
		<BILL NAME="MAAGILI260900290/15.09.26/TDS"><NAME>MAAGILI260900290/15.09.26/TDS</NAME><PARENT>Ennore Cargo</PARENT><BILLDATE>20261016</BILLDATE><CLOSINGBALANCE>337.00 Dr</CLOSINGBALANCE></BILL>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	chaReq := models.TallyExpensePushRequest{
		ExpenseInvoiceID: chaInv.ID,
		EntryKind:        tally.EntryKindExpenseCHAReimb,
		VoucherDate:      "2026-10-16",
	}
	repInsuff, err := env.svc.RunExpenseSafetyCheck(chaReq)
	if err != nil {
		t.Fatalf("RunExpenseSafetyCheck(SETTLE insufficient): %v", err)
	}
	if repInsuff.CanPush {
		t.Fatalf("expected SETTLE with insufficient pending amount to block")
	}

	// 2b. Opposite-side sufficient vendor bill + same-side existing CHA bill 377A (ADD) -> PASSES with updated total warning!
	mockCfg.mu.Lock()
	mockCfg.pendingBillsByLdg["Ennore Cargo"] = `<ENVELOPE><BODY><DATA><COLLECTION>
		<BILL NAME="MAAGILI260900290/15.09.26"><NAME>MAAGILI260900290/15.09.26</NAME><PARENT>Ennore Cargo</PARENT><BILLDATE>20261016</BILLDATE><CLOSINGBALANCE>19855.00 Cr</CLOSINGBALANCE></BILL>
		<BILL NAME="MAAGILI260900290/15.09.26/TDS"><NAME>MAAGILI260900290/15.09.26/TDS</NAME><PARENT>Ennore Cargo</PARENT><BILLDATE>20261016</BILLDATE><CLOSINGBALANCE>337.00 Dr</CLOSINGBALANCE></BILL>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.pendingBillsByLdg["MANTHRA SHIPPING"] = `<ENVELOPE><BODY><DATA><COLLECTION>
		<BILL NAME="377A/14.10.26"><NAME>377A/14.10.26</NAME><PARENT>MANTHRA SHIPPING</PARENT><BILLDATE>20261016</BILLDATE><CLOSINGBALANCE>51684.00 Cr</CLOSINGBALANCE></BILL>
		<BILL NAME="377A/14.10.26/TDS"><NAME>377A/14.10.26/TDS</NAME><PARENT>MANTHRA SHIPPING</PARENT><BILLDATE>20261016</BILLDATE><CLOSINGBALANCE>876.00 Dr</CLOSINGBALANCE></BILL>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	repAdd, err := env.svc.RunExpenseSafetyCheck(chaReq)
	if err != nil {
		t.Fatalf("RunExpenseSafetyCheck(ADD): %v", err)
	}
	if !repAdd.CanPush {
		t.Fatalf("expected SETTLE + ADD (377A) to pass, got blocking=%v", repAdd.BlockingReasons)
	}
	foundUpdatedTotalWarn := false
	for _, w := range repAdd.Warnings {
		if strings.Contains(w, "51684") && strings.Contains(w, "71539") {
			foundUpdatedTotalWarn = true
			break
		}
	}
	if !foundUpdatedTotalWarn {
		t.Fatalf("expected ADD warning showing updated total 51684 -> 71539, got warnings=%v", repAdd.Warnings)
	}
}

func TestExpenseSafety_Check5AllocationScanAndClubbedDuplicate(t *testing.T) {
	env := setupExpenseTestEnv(t, "COMP-1")
	mockCfg := newDefaultExpenseMockTally()
	srv := startMockExpenseTallyServer(t, mockCfg)
	env.configureExpenseDefaults(srv.URL, true)

	// 1. Two distinct vendor bills on the SAME shipment (both share SHP-99/01.10.26 in <REFERENCE>) must NOT block each other
	inv1 := env.createDirectInvoice(env.providerDirectID, "500", "2026-10-02", 1000000, true)
	inv2 := env.createDirectInvoice(env.providerDirectID, "VLI261103408", "2026-10-03", 1500000, true)

	// Mock Tally already contains Voucher for inv1 ("500"), with SHP-99/01.10.26 in <REFERENCE> and omitted header <AMOUNT>
	mockCfg.mu.Lock()
	mockCfg.journalVouchersXML = `<ENVELOPE><BODY><DATA><COLLECTION>
		<VOUCHER REMOTEID="OTHER-500">
			<MASTERID>801</MASTERID>
			<VOUCHERNUMBER>101</VOUCHERNUMBER>
			<VOUCHERTYPENAME>Expenses Journal</VOUCHERTYPENAME>
			<DATE>20261005</DATE>
			<REFERENCE>SHP-99/01.10.26</REFERENCE>
			<PARTYLEDGERNAME>CU Global Logistics</PARTYLEDGERNAME>
			<REMOTEID>OTHER-500</REMOTEID>
			<ALLLEDGERENTRIES.LIST>
				<LEDGERNAME>LCL Charges</LEDGERNAME>
				<AMOUNT>-10000.00</AMOUNT>
			</ALLLEDGERENTRIES.LIST>
			<ALLLEDGERENTRIES.LIST>
				<LEDGERNAME>CU Global Logistics</LEDGERNAME>
				<AMOUNT>11600.00</AMOUNT>
				<BILLALLOCATIONS.LIST>
					<NAME>500/02.10.26</NAME>
					<BILLTYPE>New Ref</BILLTYPE>
					<AMOUNT>11800.00</AMOUNT>
				</BILLALLOCATIONS.LIST>
				<BILLALLOCATIONS.LIST>
					<NAME>500/02.10.26/tds</NAME>
					<BILLTYPE>New Ref</BILLTYPE>
					<AMOUNT>-200.00</AMOUNT>
				</BILLALLOCATIONS.LIST>
			</ALLLEDGERENTRIES.LIST>
		</VOUCHER>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	// Pushing inv2 ("VLI261103408") on the same shipment MUST succeed despite shared shipment <REFERENCE>
	res2, err := env.svc.PushExpenseVoucher(models.TallyExpensePushRequest{
		ExpenseInvoiceID: inv2.ID,
		EntryKind:        tally.EntryKindExpenseBill,
		VoucherDate:      "2026-10-05",
	})
	if err != nil || res2.Status != "PUSHED" {
		t.Fatalf("expected second distinct bill VLI261103408 on same shipment to push cleanly, got res=%+v err=%v", res2, err)
	}

	// Pushing inv1 ("500") MUST block as duplicate (Voucher #101)
	if res1, err1 := env.svc.PushExpenseVoucher(models.TallyExpensePushRequest{
		ExpenseInvoiceID: inv1.ID,
		EntryKind:        tally.EntryKindExpenseBill,
		VoucherDate:      "2026-10-05",
	}); err1 == nil || res1.Status != "BLOCKED" || !strings.Contains(res1.Message, "101") {
		t.Fatalf("expected inv1 to block on duplicate Vch #101, got res=%+v err=%v", res1, err1)
	}

	// 2. Clubbed Tally voucher Vch 253 (header <AMOUNT> omitted = 0, Journal type = "Journal", contains TLLIS102603590/11.11.26)
	spYasuda, err := env.expSvc.CreateServiceProvider(models.ServiceProviderInput{
		Name:  "YASUDA LOGISTICS",
		GSTIN: "33AAACY1234F1ZT",
		State: "Tamil Nadu",
	})
	if err != nil {
		t.Fatalf("create YASUDA: %v", err)
	}
	if _, err := env.svc.SaveExpenseMappings(models.TallyExpenseMappingsInput{
		ServiceProviderMappings: []models.TallyServiceProviderMappingInput{
			{ServiceProviderID: env.providerDirectID, TallyLedgerName: "CU Global Logistics"},
			{ServiceProviderID: env.providerVendorID, TallyLedgerName: "Ennore Cargo"},
			{ServiceProviderID: env.providerCHAID, TallyLedgerName: "MANTHRA SHIPPING"},
			{ServiceProviderID: spYasuda.ID, TallyLedgerName: "YASUDA LOGISTICS"},
		},
		ExpenseTypeMappings: []models.TallyExpenseTypeMappingInput{
			{ExpenseTypeID: eID(env.etLCLID), ShipmentMode: "", TallyExpenseLedger: "LCL Charges"},
		},
	}); err != nil {
		t.Fatalf("save YASUDA mapping: %v", err)
	}
	tllisInv := env.createDirectInvoice(spYasuda.ID, "TLLIS102603590", "2026-11-11", 250000, false)

	mockCfg.mu.Lock()
	mockCfg.journalVouchersXML = `<ENVELOPE><BODY><DATA><COLLECTION>
		<VOUCHER REMOTEID="MANUAL-253">
			<MASTERID>1253</MASTERID>
			<VOUCHERNUMBER>253</VOUCHERNUMBER>
			<VOUCHERTYPENAME>Journal</VOUCHERTYPENAME>
			<DATE>20261118</DATE>
			<REFERENCE>DEVP/INZI260827-01/27.08.26</REFERENCE>
			<PARTYLEDGERNAME>YASUDA LOGISTICS</PARTYLEDGERNAME>
			<REMOTEID>MANUAL-253</REMOTEID>
			<ALLLEDGERENTRIES.LIST>
				<LEDGERNAME>YASUDA LOGISTICS</LEDGERNAME>
				<AMOUNT>22075.00</AMOUNT>
				<BILLALLOCATIONS.LIST>
					<NAME>YLLIS102602591/16.09.26</NAME>
					<BILLTYPE>New Ref</BILLTYPE>
					<AMOUNT>19506.00</AMOUNT>
				</BILLALLOCATIONS.LIST>
				<BILLALLOCATIONS.LIST>
					<NAME>YLLIS102602591/16.09.26/tds</NAME>
					<BILLTYPE>New Ref</BILLTYPE>
					<AMOUNT>-381.00</AMOUNT>
				</BILLALLOCATIONS.LIST>
				<BILLALLOCATIONS.LIST>
					<NAME>tllis102603590/11.11.26</NAME>
					<BILLTYPE>New Ref</BILLTYPE>
					<AMOUNT>2950.00</AMOUNT>
				</BILLALLOCATIONS.LIST>
			</ALLLEDGERENTRIES.LIST>
		</VOUCHER>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	tllisRes, tllisErr := env.svc.PushExpenseVoucher(models.TallyExpensePushRequest{
		ExpenseInvoiceID: tllisInv.ID,
		EntryKind:        tally.EntryKindExpenseBill,
		VoucherDate:      "2026-11-18",
	})
	if tllisErr == nil || tllisRes.Status != "BLOCKED" || !strings.Contains(tllisRes.Message, "253") {
		t.Fatalf("expected clubbed TLLIS102603590 to block naming Tally Vch #253, got res=%+v err=%v", tllisRes, tllisErr)
	}

	// 3. XML_EXPORTED adoption by RemoteID
	invAdopt := env.createDirectInvoice(env.providerDirectID, "ADOPT-01", "2026-11-10", 500000, true)
	xmlRes, err := env.svc.ExportExpenseVoucherXML(models.TallyExpensePushRequest{
		ExpenseInvoiceID: invAdopt.ID,
		EntryKind:        tally.EntryKindExpenseBill,
		VoucherDate:      "2026-11-12",
	})
	if err != nil {
		t.Fatalf("ExportExpenseVoucherXML(adopt): %v", err)
	}
	mockCfg.mu.Lock()
	mockCfg.journalVouchersXML = fmt.Sprintf(`<ENVELOPE><BODY><DATA><COLLECTION>
		<VOUCHER>
			<MASTERID>9911</MASTERID>
			<VOUCHERNUMBER>EXP/XML/99</VOUCHERNUMBER>
			<VOUCHERTYPENAME>Expenses Journal</VOUCHERTYPENAME>
			<DATE>20261112</DATE>
			<REMOTEID>%s</REMOTEID>
		</VOUCHER>
	</COLLECTION></DATA></BODY></ENVELOPE>`, xmlRes.RemoteID)
	callsBefore := mockCfg.importCalls
	mockCfg.mu.Unlock()

	adoptRes, err := env.svc.PushExpenseVoucher(models.TallyExpensePushRequest{
		ExpenseInvoiceID: invAdopt.ID,
		EntryKind:        tally.EntryKindExpenseBill,
		VoucherDate:      "2026-11-12",
	})
	if err != nil || !adoptRes.Adopted || adoptRes.Status != "PUSHED" || adoptRes.LogID != xmlRes.LogID {
		t.Fatalf("expected XML_EXPORTED log %s to be adopted as PUSHED, got res=%+v err=%v", xmlRes.LogID, adoptRes, err)
	}
	if mockCfg.importCalls != callsBefore {
		t.Fatalf("expected 0 new Import Data HTTP calls on adoption, got %d -> %d", callsBefore, mockCfg.importCalls)
	}

	// 4. Case-insensitive /tds and CHA transfer allocation duplicate detection in Check 5
	chaDupInv := env.createCHAInvoice("I24SL1126/071705", "2026-11-19", "482A", "2026-11-23", 4567100)
	if _, err := env.svc.MarkExpenseManualDone(models.TallyExpenseManualDoneRequest{
		ExpenseInvoiceID:   chaDupInv.ID,
		EntryKind:          tally.EntryKindExpenseBill,
		TallyVoucherNumber: "431",
		VoucherDate:        "2026-11-25",
	}); err != nil {
		t.Fatalf("MarkExpenseManualDone(chaDupInv BILL): %v", err)
	}
	mockCfg.mu.Lock()
	mockCfg.pendingBillsByLdg["Ennore Cargo"] = `<ENVELOPE><BODY><DATA><COLLECTION>
		<BILL NAME="i24sl1126/071705/19.11.26"><NAME>i24sl1126/071705/19.11.26</NAME><PARENT>Ennore Cargo</PARENT><BILLDATE>20261125</BILLDATE><CLOSINGBALANCE>53891.00 Cr</CLOSINGBALANCE></BILL>
		<BILL NAME="i24sl1126/071705/19.11.26/tds"><NAME>i24sl1126/071705/19.11.26/tds</NAME><PARENT>Ennore Cargo</PARENT><BILLDATE>20261125</BILLDATE><CLOSINGBALANCE>913.00 Dr</CLOSINGBALANCE></BILL>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.journalVouchersXML = `<ENVELOPE><BODY><DATA><COLLECTION>
		<VOUCHER>
			<MASTERID>1432</MASTERID>
			<VOUCHERNUMBER>432</VOUCHERNUMBER>
			<VOUCHERTYPENAME>Journal</VOUCHERTYPENAME>
			<DATE>20261125</DATE>
			<ALLLEDGERENTRIES.LIST>
				<LEDGERNAME>Ennore Cargo</LEDGERNAME>
				<AMOUNT>-52978.00</AMOUNT>
				<BILLALLOCATIONS.LIST>
					<NAME>i24sl1126/071705/19.11.26</NAME>
					<BILLTYPE>Agst Ref</BILLTYPE>
					<AMOUNT>-53891.00</AMOUNT>
				</BILLALLOCATIONS.LIST>
				<BILLALLOCATIONS.LIST>
					<NAME>i24sl1126/071705/19.11.26/tds</NAME>
					<BILLTYPE>Agst Ref</BILLTYPE>
					<AMOUNT>913.00</AMOUNT>
				</BILLALLOCATIONS.LIST>
			</ALLLEDGERENTRIES.LIST>
			<ALLLEDGERENTRIES.LIST>
				<LEDGERNAME>MANTHRA SHIPPING</LEDGERNAME>
				<AMOUNT>52978.00</AMOUNT>
				<BILLALLOCATIONS.LIST>
					<NAME>482a/23.11.26</NAME>
					<BILLTYPE>New Ref</BILLTYPE>
					<AMOUNT>53891.00</AMOUNT>
				</BILLALLOCATIONS.LIST>
				<BILLALLOCATIONS.LIST>
					<NAME>482a/23.11.26/tds</NAME>
					<BILLTYPE>New Ref</BILLTYPE>
					<AMOUNT>-913.00</AMOUNT>
				</BILLALLOCATIONS.LIST>
			</ALLLEDGERENTRIES.LIST>
		</VOUCHER>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	chaDupRes, chaDupErr := env.svc.PushExpenseVoucher(models.TallyExpensePushRequest{
		ExpenseInvoiceID: chaDupInv.ID,
		EntryKind:        tally.EntryKindExpenseCHAReimb,
		VoucherDate:      "2026-11-25",
	})
	if chaDupErr == nil || chaDupRes.Status != "BLOCKED" || !strings.Contains(chaDupRes.Message, "432") {
		t.Fatalf("expected CHA duplicate scan with case-insensitive /tds to block naming Vch #432, got res=%+v err=%v", chaDupRes, chaDupErr)
	}
}

func eID(s string) string { return s }

func TestPushBothExpenseVouchers_RefetchAndPartialFailure(t *testing.T) {
	env := setupExpenseTestEnv(t, "COMP-1")
	mockCfg := newDefaultExpenseMockTally()

	// Mock Tally simulates Tally state dynamically:
	// Once EXPENSE_BILL for KINVLCL is imported, FetchPendingBills("Ennore Cargo") starts returning KINVLCL bills,
	// AND once EXPENSE_CHA_REIMB is imported, FetchPendingBills("MANTHRA SHIPPING") starts returning 377A bills!
	mockCfg.importResponseFn = func(body string) string {
		if strings.Contains(body, "KINVLCL262715765/09.10.26/TDS") && strings.Contains(body, "<BILLTYPE>Agst Ref</BILLTYPE>") {
			// CHA voucher
			mockCfg.mu.Lock()
			mockCfg.pendingBillsByLdg["MANTHRA SHIPPING"] = `<ENVELOPE><BODY><DATA><COLLECTION>
				<BILL NAME="377A/14.10.26"><NAME>377A/14.10.26</NAME><PARENT>MANTHRA SHIPPING</PARENT><BILLDATE>20261016</BILLDATE><CLOSINGBALANCE>51684.00 Cr</CLOSINGBALANCE></BILL>
				<BILL NAME="377A/14.10.26/TDS"><NAME>377A/14.10.26/TDS</NAME><PARENT>MANTHRA SHIPPING</PARENT><BILLDATE>20261016</BILLDATE><CLOSINGBALANCE>876.00 Dr</CLOSINGBALANCE></BILL>
			</COLLECTION></DATA></BODY></ENVELOPE>`
			mockCfg.mu.Unlock()
			return `<RESPONSE><CREATED>1</CREATED><ALTERED>0</ALTERED><ERRORS>0</ERRORS><LASTVCHID>2310</LASTVCHID><VCHNUMBER>231</VCHNUMBER></RESPONSE>`
		}
		if strings.Contains(body, "KINVLCL262715765/09.10.26") {
			// Bill voucher -> now Ennore Cargo has pending bills!
			mockCfg.mu.Lock()
			mockCfg.pendingBillsByLdg["Ennore Cargo"] = `<ENVELOPE><BODY><DATA><COLLECTION>
				<BILL NAME="KINVLCL262715765/09.10.26"><NAME>KINVLCL262715765/09.10.26</NAME><PARENT>Ennore Cargo</PARENT><BILLDATE>20261016</BILLDATE><CLOSINGBALANCE>51684.00 Cr</CLOSINGBALANCE></BILL>
				<BILL NAME="KINVLCL262715765/09.10.26/TDS"><NAME>KINVLCL262715765/09.10.26/TDS</NAME><PARENT>Ennore Cargo</PARENT><BILLDATE>20261016</BILLDATE><CLOSINGBALANCE>876.00 Dr</CLOSINGBALANCE></BILL>
			</COLLECTION></DATA></BODY></ENVELOPE>`
			mockCfg.mu.Unlock()
			return `<RESPONSE><CREATED>1</CREATED><ALTERED>0</ALTERED><ERRORS>0</ERRORS><LASTVCHID>2300</LASTVCHID><VCHNUMBER>230</VCHNUMBER></RESPONSE>`
		}
		if strings.Contains(body, "FAIL-CHA/10.10.26/TDS") && strings.Contains(body, "<BILLTYPE>Agst Ref</BILLTYPE>") {
			return `<RESPONSE><CREATED>0</CREATED><ALTERED>0</ALTERED><ERRORS>1</ERRORS><LINEERROR>Simulated CHA rejection</LINEERROR></RESPONSE>`
		}
		if strings.Contains(body, "FAIL-CHA/10.10.26") {
			mockCfg.mu.Lock()
			mockCfg.pendingBillsByLdg["Ennore Cargo"] = `<ENVELOPE><BODY><DATA><COLLECTION>
				<BILL NAME="FAIL-CHA/10.10.26"><NAME>FAIL-CHA/10.10.26</NAME><PARENT>Ennore Cargo</PARENT><BILLDATE>20261016</BILLDATE><CLOSINGBALANCE>11800.00 Cr</CLOSINGBALANCE></BILL>
				<BILL NAME="FAIL-CHA/10.10.26/TDS"><NAME>FAIL-CHA/10.10.26/TDS</NAME><PARENT>Ennore Cargo</PARENT><BILLDATE>20261016</BILLDATE><CLOSINGBALANCE>200.00 Dr</CLOSINGBALANCE></BILL>
			</COLLECTION></DATA></BODY></ENVELOPE>`
			mockCfg.mu.Unlock()
			return `<RESPONSE><CREATED>1</CREATED><ALTERED>0</ALTERED><ERRORS>0</ERRORS><LASTVCHID>3001</LASTVCHID><VCHNUMBER>301</VCHNUMBER></RESPONSE>`
		}
		return `<RESPONSE><CREATED>1</CREATED><ALTERED>0</ALTERED><ERRORS>0</ERRORS><LASTVCHID>9501</LASTVCHID><VCHNUMBER>951</VCHNUMBER></RESPONSE>`
	}

	srv := startMockExpenseTallyServer(t, mockCfg)
	env.configureExpenseDefaults(srv.URL, true)

	// 1. Sequential PushBothExpenseVouchers re-fetches pending bills after EXPENSE_BILL so CHA sees newly created bills
	inv1 := env.createCHAInvoice("KINVLCL262715765", "2026-10-09", "377A", "2026-10-14", 4380000)
	bothOK, err := env.svc.PushBothExpenseVouchers(
		models.TallyExpensePushRequest{ExpenseInvoiceID: inv1.ID, EntryKind: tally.EntryKindExpenseBill, VoucherDate: "2026-10-16"},
		models.TallyExpensePushRequest{ExpenseInvoiceID: inv1.ID, EntryKind: tally.EntryKindExpenseCHAReimb, VoucherDate: "2026-10-16"},
	)
	if err != nil {
		t.Fatalf("PushBothExpenseVouchers failed: %v", err)
	}
	if !bothOK.AllSucceeded || bothOK.Bill == nil || bothOK.Bill.Status != "PUSHED" || bothOK.CHA == nil || bothOK.CHA.Status != "PUSHED" {
		t.Fatalf("expected both Bill & CHA PUSHED, got %+v", bothOK)
	}
	if mockCfg.pendingBillsCalls < 3 {
		t.Fatalf("expected pending bills re-fetched across Bill and CHA, got %d calls", mockCfg.pendingBillsCalls)
	}

	// Second invoice sharing 377A automatically resolves CHA to Agst Ref (ADD) in Preview!
	inv2 := env.createCHAInvoice("MAAGILI260900290", "2026-09-15", "377A", "2026-10-14", 1682700)
	previews2, err := env.svc.PreviewExpenseVouchers(inv2.ID)
	if err != nil || previews2.CHA == nil {
		t.Fatalf("PreviewExpenseVouchers(inv2) failed: %v", err)
	}
	if previews2.CHA.RefType != "Agst Ref" || previews2.CHA.Lines[1].Purpose != tally.ExpensePurposeAdd {
		t.Fatalf("expected second 377A CHA preview to auto-resolve Agst Ref ADD, got refType=%q purpose=%q", previews2.CHA.RefType, previews2.CHA.Lines[1].Purpose)
	}

	// 2. Partial failure: Bill succeeds (PUSHED), CHA rejected (FAILED) -> CHA can be retried alone!
	invFail := env.createCHAInvoice("FAIL-CHA", "2026-10-10", "999A", "2026-10-12", 1000000)
	bothPartial, err := env.svc.PushBothExpenseVouchers(
		models.TallyExpensePushRequest{ExpenseInvoiceID: invFail.ID, EntryKind: tally.EntryKindExpenseBill, VoucherDate: "2026-10-16"},
		models.TallyExpensePushRequest{ExpenseInvoiceID: invFail.ID, EntryKind: tally.EntryKindExpenseCHAReimb, VoucherDate: "2026-10-16"},
	)
	if err != nil {
		t.Fatalf("PushBothExpenseVouchers(partial) unexpected error: %v", err)
	}
	if bothPartial.AllSucceeded || bothPartial.Bill == nil || bothPartial.Bill.Status != "PUSHED" || bothPartial.CHA == nil || bothPartial.CHA.Status != "FAILED" {
		t.Fatalf("expected Bill=PUSHED and CHA=FAILED, got %+v", bothPartial)
	}

	// Fix Tally response and retry CHA alone
	mockCfg.mu.Lock()
	mockCfg.importResponseFn = func(body string) string {
		return `<RESPONSE><CREATED>1</CREATED><ALTERED>0</ALTERED><ERRORS>0</ERRORS><LASTVCHID>3002</LASTVCHID><VCHNUMBER>302</VCHNUMBER></RESPONSE>`
	}
	mockCfg.mu.Unlock()

	retryRes, err := env.svc.PushExpenseVoucher(models.TallyExpensePushRequest{
		ExpenseInvoiceID: invFail.ID,
		EntryKind:        tally.EntryKindExpenseCHAReimb,
		VoucherDate:      "2026-10-16",
	})
	if err != nil || retryRes.Status != "PUSHED" {
		t.Fatalf("retry CHA alone failed: res=%+v err=%v", retryRes, err)
	}
}

func TestScanTallyExpenseMatches_AndBulkManualDone(t *testing.T) {
	env := setupExpenseTestEnv(t, "COMP-1")
	mockCfg := newDefaultExpenseMockTally()
	srv := startMockExpenseTallyServer(t, mockCfg)
	env.configureExpenseDefaults(srv.URL, true)

	invA := env.createDirectInvoice(env.providerDirectID, "SCAN-101", "2026-10-15", 1000000, true)
	invB := env.createDirectInvoice(env.providerDirectID, "SCAN-102", "2026-10-20", 2000000, true)

	mockCfg.mu.Lock()
	mockCfg.journalVouchersXML = `<ENVELOPE><BODY><DATA><COLLECTION>
		<VOUCHER>
			<MASTERID>5101</MASTERID>
			<VOUCHERNUMBER>MAN/101</VOUCHERNUMBER>
			<VOUCHERTYPENAME>Expenses Journal</VOUCHERTYPENAME>
			<DATE>20261016</DATE>
			<ALLLEDGERENTRIES.LIST>
				<LEDGERNAME>CU Global Logistics</LEDGERNAME>
				<AMOUNT>11600.00</AMOUNT>
				<BILLALLOCATIONS.LIST>
					<NAME>SCAN-101/15.10.26</NAME>
					<BILLTYPE>New Ref</BILLTYPE>
					<AMOUNT>11800.00</AMOUNT>
				</BILLALLOCATIONS.LIST>
			</ALLLEDGERENTRIES.LIST>
		</VOUCHER>
		<VOUCHER>
			<MASTERID>5102</MASTERID>
			<VOUCHERNUMBER>MAN/102</VOUCHERNUMBER>
			<VOUCHERTYPENAME>Journal</VOUCHERTYPENAME>
			<DATE>20261021</DATE>
			<ALLLEDGERENTRIES.LIST>
				<LEDGERNAME>CU Global Logistics</LEDGERNAME>
				<AMOUNT>23200.00</AMOUNT>
				<BILLALLOCATIONS.LIST>
					<NAME>scan-102/20.10.26</NAME>
					<BILLTYPE>New Ref</BILLTYPE>
					<AMOUNT>23600.00</AMOUNT>
				</BILLALLOCATIONS.LIST>
			</ALLLEDGERENTRIES.LIST>
		</VOUCHER>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	// Verify Operator (data.read only, NO tally.push) CAN run ScanTallyExpenseMatches, but CANNOT run BulkMarkExpenseManualDone
	env.sec.Logout()
	if _, err := env.db.Exec(`UPDATE user_roles SET role = 'operator' WHERE user_id = 'admin'`); err != nil {
		t.Fatalf("downgrade role to operator: %v", err)
	}
	if _, err := env.sec.Authenticate("admin", "StrongPass1!", false); err != nil {
		t.Fatalf("Authenticate as operator: %v", err)
	}

	matches, err := env.svc.ScanTallyExpenseMatches([]string{invA.ID, invB.ID})
	if err != nil {
		t.Fatalf("ScanTallyExpenseMatches (data.read) failed: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("expected 2 scan matches, got %d (%+v)", len(matches), matches)
	}
	if mockCfg.journalFetchCalls != 1 {
		t.Fatalf("expected single FY FetchJournalVouchersInFY call, got %d", mockCfg.journalFetchCalls)
	}
	matchByInvNo := make(map[string]models.TallyExpenseScanMatch, len(matches))
	for _, m := range matches {
		matchByInvNo[m.InvoiceNo] = m
	}
	if m101 := matchByInvNo["SCAN-101"]; m101.TallyVoucherNumber != "MAN/101" || m101.TallyMasterID != "5101" {
		t.Fatalf("unexpected match for SCAN-101: %+v", m101)
	}
	if m102 := matchByInvNo["SCAN-102"]; m102.TallyVoucherNumber != "MAN/102" || m102.TallyMasterID != "5102" {
		t.Fatalf("unexpected match for SCAN-102: %+v", m102)
	}

	bulkItems := make([]models.TallyExpenseManualDoneRequest, 0, len(matches))
	for _, m := range matches {
		bulkItems = append(bulkItems, models.TallyExpenseManualDoneRequest{
			ExpenseInvoiceID:   m.ExpenseInvoiceID,
			EntryKind:          m.EntryKind,
			TallyMasterID:      m.TallyMasterID,
			TallyVoucherNumber: m.TallyVoucherNumber,
			VoucherDate:        m.TallyVoucherDate,
			Note:               "Adopted via Scan Tally & Match",
		})
	}
	if _, err := env.svc.BulkMarkExpenseManualDone(bulkItems); err == nil {
		t.Fatalf("expected BulkMarkExpenseManualDone to fail for Operator without tally.push")
	}

	// Restore administrator role (tally.push) and apply BulkMarkExpenseManualDone
	env.sec.Logout()
	if _, err := env.db.Exec(`UPDATE user_roles SET role = 'administrator' WHERE user_id = 'admin'`); err != nil {
		t.Fatalf("restore role to administrator: %v", err)
	}
	if _, err := env.sec.Authenticate("admin", "StrongPass1!", false); err != nil {
		t.Fatalf("Authenticate admin: %v", err)
	}

	bulkRes, err := env.svc.BulkMarkExpenseManualDone(bulkItems)
	if err != nil {
		t.Fatalf("BulkMarkExpenseManualDone failed: %v", err)
	}
	if bulkRes.MarkedCount != 2 || len(bulkRes.Errors) != 0 {
		t.Fatalf("expected 2 marked with 0 errors, got %+v", bulkRes)
	}

	rows, err := env.svc.ListEligibleExpenseInvoices("")
	if err != nil || len(rows) != 2 {
		t.Fatalf("ListEligibleExpenseInvoices failed: len=%d err=%v", len(rows), err)
	}
	for _, r := range rows {
		if r.BillStatus != "MANUAL_DONE" {
			t.Fatalf("expected BillStatus MANUAL_DONE after bulk commit, got %+v", r)
		}
	}
}

func TestExpenseService_CrashRecoveryAndDeleteGuard(t *testing.T) {
	env1 := setupExpenseTestEnv(t, "COMP-1")
	env2 := setupExpenseTestEnv(t, "COMP-2")

	inv2 := env2.createDirectInvoice(env2.providerDirectID, "STUCK-EXP-1", "2026-10-12", 500000, true)

	// Seed a stuck PUSHING row in COMP-2's tally_expense_logs
	if _, err := env2.db.Exec(`
		INSERT INTO tally_expense_logs (
			id, expense_invoice_id, shipment_id, entry_kind, voucher_type, voucher_date,
			total_amount_inr, primary_ref_no, vendor_ref_no, narration, remote_id,
			status, request_xml, pushed_by, pushed_at
		) VALUES (
			'stuck-exp-log-1', ?, ?, 'EXPENSE_BILL', 'Expenses Journal', '2026-10-15',
			5900, 'SHP-99/01.10.26', 'STUCK-EXP-1/12.10.26', 'Test', 'IMPMGR-EXP-COMP-2-STUCK-BILL',
			'PUSHING', '<ENVELOPE/>', 'admin', '2026-10-15T10:00:00Z'
		)`, inv2.ID, env2.shipmentID); err != nil {
		t.Fatalf("seed stuck PUSHING expense log: %v", err)
	}

	// SetDB to COMP-2 recovers stuck PUSHING -> UNKNOWN
	env1.svc.SetDB(env2.db, "COMP-2")
	var recoveredStatus string
	if err := env2.db.QueryRow(`SELECT status FROM tally_expense_logs WHERE id = 'stuck-exp-log-1'`).Scan(&recoveredStatus); err != nil || recoveredStatus != "UNKNOWN" {
		t.Fatalf("expected SetDB to recover stuck PUSHING expense log to UNKNOWN, got %q (err=%v)", recoveredStatus, err)
	}

	// DeleteExpenseInvoice MUST reject while active UNKNOWN lock exists
	if err := env2.expSvc.DeleteExpenseInvoice(inv2.ID); err == nil {
		t.Fatalf("expected DeleteExpenseInvoice to reject while tally_expense_logs has UNKNOWN lock")
	}

	// Switch env1.svc back to COMP-1, mark MANUAL_DONE on inv1, verify DeleteExpenseInvoice blocks, UndoExpenseManualDone, then DeleteExpenseInvoice succeeds!
	env1.svc.SetDB(env1.db, "COMP-1")
	inv1 := env1.createDirectInvoice(env1.providerDirectID, "DEL-EXP-1", "2026-10-12", 500000, true)
	manRes, err := env1.svc.MarkExpenseManualDone(models.TallyExpenseManualDoneRequest{
		ExpenseInvoiceID:   inv1.ID,
		EntryKind:          tally.EntryKindExpenseBill,
		TallyVoucherNumber: "MAN-DEL-1",
	})
	if err != nil || manRes.Bill == nil {
		t.Fatalf("MarkExpenseManualDone failed: %v", err)
	}

	if err := env1.expSvc.DeleteExpenseInvoice(inv1.ID); err == nil {
		t.Fatalf("expected DeleteExpenseInvoice to reject while MANUAL_DONE lock exists")
	}

	if err := env1.svc.UndoExpenseManualDone(manRes.Bill.ID, "Need to delete duplicate invoice"); err != nil {
		t.Fatalf("UndoExpenseManualDone failed: %v", err)
	}

	if err := env1.expSvc.DeleteExpenseInvoice(inv1.ID); err != nil {
		t.Fatalf("expected DeleteExpenseInvoice to succeed after UndoExpenseManualDone, got: %v", err)
	}
}

func TestExpenseService_GoLiveDateAndGSTStateSanityWarning(t *testing.T) {
	env := setupExpenseTestEnv(t, "COMP-1")
	mockCfg := newDefaultExpenseMockTally()
	srv := startMockExpenseTallyServer(t, mockCfg)

	// Set company_profile GSTIN to Tamil Nadu (33) and expense_go_live_date = 2026-10-01
	if _, err := env.db.Exec(`UPDATE company_profile SET gstin = '33AAACI1234F1Z5'`); err != nil {
		t.Fatalf("update company_profile gstin: %v", err)
	}
	env.configureExpenseDefaults(srv.URL, true)
	if _, err := env.svc.SaveSettings(models.TallySettingsInput{
		ServerURL:                 srv.URL,
		TallyCompanyName:          "Test Import Company",
		TallyCompanyGUID:          "guid-abc-123",
		TallyLockDate:             "2026-03-31",
		LivePushEnabled:           true,
		LiveDuplicateCheckEnabled: true,
		AIFirewallEnabled:         true,
		ExpenseGoLiveDate:         "2026-10-01",
		ExpenseVoucherType:        "Expenses Journal",
	}); err != nil {
		t.Fatalf("SaveSettings go-live date: %v", err)
	}

	// Invoice dated before go-live date (2026-09-15 < 2026-10-01) -> IsLegacy=true
	legacyInv := env.createDirectInvoice(env.providerVendorID, "LEGACY-01", "2026-09-15", 1000000, false)
	// Invoice dated on/after go-live date (2026-10-15 >= 2026-10-01) with intra-state GSTIN 33 (Ennore Cargo) + IGST -> IsLegacy=false + Check 2 GST state sanity warning
	intraIGSTInv := env.createDirectInvoice(env.providerVendorID, "INTRA-IGST-01", "2026-10-15", 1000000, true)

	rows, err := env.svc.ListEligibleExpenseInvoices("")
	if err != nil || len(rows) != 2 {
		t.Fatalf("ListEligibleExpenseInvoices failed: len=%d err=%v", len(rows), err)
	}
	legacyByID := map[string]bool{}
	for _, r := range rows {
		legacyByID[r.ExpenseInvoiceID] = r.IsLegacy
	}
	if !legacyByID[legacyInv.ID] {
		t.Fatalf("expected legacyInv (%s) to have IsLegacy=true", legacyInv.ID)
	}
	if legacyByID[intraIGSTInv.ID] {
		t.Fatalf("expected intraIGSTInv (%s) to have IsLegacy=false", intraIGSTInv.ID)
	}

	rep, err := env.svc.RunExpenseSafetyCheck(models.TallyExpensePushRequest{
		ExpenseInvoiceID: intraIGSTInv.ID,
		EntryKind:        tally.EntryKindExpenseBill,
		VoucherDate:      "2026-10-16",
	})
	if err != nil {
		t.Fatalf("RunExpenseSafetyCheck failed: %v", err)
	}
	if !rep.CanPush {
		t.Fatalf("expected intra-state IGST warning to be non-blocking, got blocking=%v", rep.BlockingReasons)
	}
	foundGSTWarn := false
	for _, w := range rep.Warnings {
		if strings.Contains(w, "33") && strings.Contains(strings.ToLower(w), "igst") {
			foundGSTWarn = true
			break
		}
	}
	if !foundGSTWarn {
		t.Fatalf("expected Check 2 GST state sanity warning mentioning state 33 & IGST, got warnings=%v", rep.Warnings)
	}

	// Inter-state GSTIN 29 (CU Global Logistics) with CGST+SGST also emits non-blocking warning
	interCGSTInv := env.createDirectInvoice(env.providerDirectID, "INTER-CGST-01", "2026-10-15", 1000000, false)
	repInter, err := env.svc.RunExpenseSafetyCheck(models.TallyExpensePushRequest{
		ExpenseInvoiceID: interCGSTInv.ID,
		EntryKind:        tally.EntryKindExpenseBill,
		VoucherDate:      "2026-10-16",
	})
	if err != nil || !repInter.CanPush {
		t.Fatalf("expected inter-state CGST+SGST warning to be non-blocking, got rep=%+v err=%v", repInter, err)
	}
	foundInterWarn := false
	for _, w := range repInter.Warnings {
		if strings.Contains(w, "29") && strings.Contains(w, "33") && strings.Contains(strings.ToLower(w), "cgst") {
			foundInterWarn = true
			break
		}
	}
	if !foundInterWarn {
		t.Fatalf("expected inter-state GST sanity warning mentioning 29 vs 33 & CGST, got %v", repInter.Warnings)
	}

	// Empty company GSTIN -> skip warning gracefully
	if _, err := env.db.Exec(`UPDATE company_profile SET gstin = ''`); err != nil {
		t.Fatalf("clear company_profile gstin: %v", err)
	}
	repNoGSTIN, err := env.svc.RunExpenseSafetyCheck(models.TallyExpensePushRequest{
		ExpenseInvoiceID: intraIGSTInv.ID,
		EntryKind:        tally.EntryKindExpenseBill,
		VoucherDate:      "2026-10-16",
	})
	if err != nil || !repNoGSTIN.CanPush {
		t.Fatalf("expected Check 2 to skip GST state sanity warning gracefully when company GSTIN empty, got rep=%+v err=%v", repNoGSTIN, err)
	}
}

func TestExpenseService_VerifyResetDriftAndLifecycle(t *testing.T) {
	env := setupExpenseTestEnv(t, "COMP-1")
	mockCfg := newDefaultExpenseMockTally()
	mockCfg.importDelay = 2500 * time.Millisecond
	srv := startMockExpenseTallyServer(t, mockCfg)
	env.configureExpenseDefaults(srv.URL, true)

	if _, err := env.db.Exec(`UPDATE tally_settings SET write_timeout_sec = 1 WHERE id = 1`); err != nil {
		t.Fatalf("set write_timeout_sec: %v", err)
	}

	inv := env.createDirectInvoice(env.providerDirectID, "LIFE-01", "2026-10-20", 1000000, true)

	// 1. Timeout -> UNKNOWN -> Verify finds in Tally -> PUSHED
	pushRes, err := env.svc.PushExpenseVoucher(models.TallyExpensePushRequest{
		ExpenseInvoiceID: inv.ID,
		EntryKind:        tally.EntryKindExpenseBill,
		VoucherDate:      "2026-10-22",
	})
	if err != nil || pushRes.Status != "UNKNOWN" {
		t.Fatalf("expected UNKNOWN status on timeout, got res=%+v err=%v", pushRes, err)
	}

	mockCfg.mu.Lock()
	mockCfg.existingVouchers = fmt.Sprintf(`<ENVELOPE><BODY><DATA><COLLECTION>
		<VOUCHER><MASTERID>7701</MASTERID><VOUCHERNUMBER>EXP/77</VOUCHERNUMBER><VOUCHERTYPENAME>Expenses Journal</VOUCHERTYPENAME><DATE>20261022</DATE><REMOTEID>%s</REMOTEID></VOUCHER>
	</COLLECTION></DATA></BODY></ENVELOPE>`, pushRes.RemoteID)
	mockCfg.mu.Unlock()

	verRes, err := env.svc.VerifyExpensePushStatus(pushRes.LogID)
	if err != nil || !verRes.FoundInTally || verRes.CurrentStatus != "PUSHED" {
		t.Fatalf("VerifyExpensePushStatus failed: res=%+v err=%v", verRes, err)
	}

	// 2. Edit invoice after push -> Drift detected in ListEligibleExpenseInvoices
	if _, err := env.expSvc.UpdateExpenseInvoice(models.ExpenseInvoiceRequest{
		ID:                inv.ID,
		ShipmentID:        inv.ShipmentID,
		ServiceProviderID: inv.ServiceProviderID,
		InvoiceNo:         inv.InvoiceNo,
		InvoiceDate:       inv.InvoiceDate,
		Currency:          "INR",
		Version:           inv.Version,
		Lines: []models.ExpenseLineInput{
			{ExpenseTypeID: env.etLCLID, AmountPaise: 1200000, IGSTRateBP: 1800, TDSRateBP: 200},
		},
	}); err != nil {
		t.Fatalf("UpdateExpenseInvoice drift test: %v", err)
	}

	qRows, err := env.svc.ListEligibleExpenseInvoices("LIFE-01")
	if err != nil || len(qRows) != 1 || !qRows[0].ChangedAfterPush || !qRows[0].BillChangedAfterPush {
		t.Fatalf("expected ChangedAfterPush=true after invoice edit, got rows=%+v err=%v", qRows, err)
	}

	// 3. ResetExpensePushLock blocks while present in Tally, succeeds when absent
	if err := env.svc.ResetExpensePushLock(pushRes.LogID, "Deleted in Tally"); err == nil {
		t.Fatalf("expected ResetExpensePushLock to block while voucher still exists in Tally")
	}
	mockCfg.mu.Lock()
	mockCfg.existingVouchers = `<ENVELOPE><BODY><DATA><COLLECTION></COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	if err := env.svc.ResetExpensePushLock(pushRes.LogID, "Deleted in Tally"); err != nil {
		t.Fatalf("ResetExpensePushLock failed: %v", err)
	}
	logs, err := env.svc.ListExpensePushLogs(inv.ID)
	if err != nil || len(logs) != 1 || logs[0].Status != "RESET" {
		t.Fatalf("expected log status RESET, got %+v err=%v", logs, err)
	}

	// Verify XML output is valid XML on ExportExpenseVoucherXML
	xmlRes, err := env.svc.ExportExpenseVoucherXML(models.TallyExpensePushRequest{
		ExpenseInvoiceID: inv.ID,
		EntryKind:        tally.EntryKindExpenseBill,
		VoucherDate:      "2026-10-22",
	})
	if err != nil {
		t.Fatalf("ExportExpenseVoucherXML after RESET failed: %v", err)
	}
	var parsedEnv any
	if err := xml.Unmarshal([]byte(xmlRes.XMLContent), &parsedEnv); err != nil {
		t.Fatalf("exported XML invalid: %v", err)
	}
}

func TestExpenseSafety_PersistedBillDateOverridesCallerBillVoucherDate(t *testing.T) {
	env := setupExpenseTestEnv(t, "COMP-1")
	mockCfg := newDefaultExpenseMockTally()
	srv := startMockExpenseTallyServer(t, mockCfg)
	env.configureExpenseDefaults(srv.URL, true)

	inv := env.createCHAInvoice("BILLDATE-OV-01", "2026-11-19", "490A", "2026-11-23", 1000000)

	// 1. Offline mode: EXPENSE_BILL is XML_EXPORTED on 2026-11-25
	if _, err := env.svc.ExportExpenseVoucherXML(models.TallyExpensePushRequest{
		ExpenseInvoiceID: inv.ID,
		EntryKind:        tally.EntryKindExpenseBill,
		VoucherDate:      "2026-11-25",
	}); err != nil {
		t.Fatalf("ExportExpenseVoucherXML(BILL) failed: %v", err)
	}

	// Caller passes an earlier spoofed BillVoucherDate (2026-11-20) with CHAVoucherDate (2026-11-24).
	// Persisted EXPENSE_BILL XML_EXPORTED log date (2026-11-25) MUST take precedence and block!
	chaEarlyOffline := models.TallyExpensePushRequest{
		ExpenseInvoiceID: inv.ID,
		EntryKind:        tally.EntryKindExpenseCHAReimb,
		VoucherDate:      "2026-11-24",
		BillVoucherDate:  "2026-11-20",
	}
	if _, err := env.svc.ExportExpenseVoucherXML(chaEarlyOffline); err == nil || !strings.Contains(err.Error(), "2026-11-25") {
		t.Fatalf("expected ExportExpenseVoucherXML(CHA) to enforce persisted 2026-11-25 bill date over caller BillVoucherDate, got err=%v", err)
	}

	// 2. Live mode: EXPENSE_BILL is PUSHED/MANUAL_DONE on 2026-11-25
	mockCfg.mu.Lock()
	mockCfg.pendingBillsByLdg["Ennore Cargo"] = `<ENVELOPE><BODY><DATA><COLLECTION>
		<BILL NAME="BILLDATE-OV-01/19.11.26"><NAME>BILLDATE-OV-01/19.11.26</NAME><PARENT>Ennore Cargo</PARENT><BILLDATE>20261125</BILLDATE><CLOSINGBALANCE>11800.00 Cr</CLOSINGBALANCE></BILL>
		<BILL NAME="BILLDATE-OV-01/19.11.26/TDS"><NAME>BILLDATE-OV-01/19.11.26/TDS</NAME><PARENT>Ennore Cargo</PARENT><BILLDATE>20261125</BILLDATE><CLOSINGBALANCE>200.00 Dr</CLOSINGBALANCE></BILL>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	if _, err := env.svc.MarkExpenseManualDone(models.TallyExpenseManualDoneRequest{
		ExpenseInvoiceID:   inv.ID,
		EntryKind:          tally.EntryKindExpenseBill,
		TallyVoucherNumber: "490",
		VoucherDate:        "2026-11-25",
	}); err != nil {
		t.Fatalf("MarkExpenseManualDone(BILL) failed: %v", err)
	}

	// Spoofed caller BillVoucherDate (2026-11-20) MUST NOT bypass persisted MANUAL_DONE bill date (2026-11-25)
	rep, err := env.svc.RunExpenseSafetyCheck(chaEarlyOffline)
	if err != nil {
		t.Fatalf("RunExpenseSafetyCheck failed: %v", err)
	}
	if rep.CanPush || rep.CanExportXML {
		t.Fatalf("expected persisted EXPENSE_BILL date 2026-11-25 to block CHAVoucherDate 2026-11-24 despite caller BillVoucherDate=2026-11-20; got rep=%+v", rep)
	}
	foundDateBlock := false
	for _, b := range rep.BlockingReasons {
		if strings.Contains(b, "2026-11-25") && strings.Contains(b, "2026-11-24") {
			foundDateBlock = true
			break
		}
	}
	if !foundDateBlock {
		t.Fatalf("expected blocking reason naming 2026-11-25 and 2026-11-24, got %v", rep.BlockingReasons)
	}

	if res, err := env.svc.PushExpenseVoucher(chaEarlyOffline); err == nil || res.Status != "BLOCKED" {
		t.Fatalf("expected PushExpenseVoucher(CHA) to block on persisted bill date, got res=%+v err=%v", res, err)
	}
}

func TestExpenseService_StaleCacheBillwiseMismatchRebuildsPreviewAndXML(t *testing.T) {
	env := setupExpenseTestEnv(t, "COMP-1")
	mockCfg := newDefaultExpenseMockTally()

	var capturedImportBodies []string
	mockCfg.importResponseFn = func(body string) string {
		capturedImportBodies = append(capturedImportBodies, body)
		if strings.Contains(body, "STALE-BW-01/19.11.26") && !strings.Contains(body, "<BILLTYPE>Agst Ref</BILLTYPE>") {
			mockCfg.mu.Lock()
			mockCfg.pendingBillsByLdg["Ennore Cargo"] = `<ENVELOPE><BODY><DATA><COLLECTION>
				<BILL NAME="STALE-BW-01/19.11.26"><NAME>STALE-BW-01/19.11.26</NAME><PARENT>Ennore Cargo</PARENT><BILLDATE>20261125</BILLDATE><CLOSINGBALANCE>11800.00 Cr</CLOSINGBALANCE></BILL>
				<BILL NAME="STALE-BW-01/19.11.26/TDS"><NAME>STALE-BW-01/19.11.26/TDS</NAME><PARENT>Ennore Cargo</PARENT><BILLDATE>20261125</BILLDATE><CLOSINGBALANCE>200.00 Dr</CLOSINGBALANCE></BILL>
			</COLLECTION></DATA></BODY></ENVELOPE>`
			mockCfg.mu.Unlock()
			return `<RESPONSE><CREATED>1</CREATED><ALTERED>0</ALTERED><ERRORS>0</ERRORS><LASTVCHID>8801</LASTVCHID><VCHNUMBER>881</VCHNUMBER></RESPONSE>`
		}
		return `<RESPONSE><CREATED>1</CREATED><ALTERED>0</ALTERED><ERRORS>0</ERRORS><LASTVCHID>8802</LASTVCHID><VCHNUMBER>882</VCHNUMBER></RESPONSE>`
	}

	srv := startMockExpenseTallyServer(t, mockCfg)
	env.configureExpenseDefaults(srv.URL, true)

	// Seed STALE tally_ledger_cache with is_billwise_on = 0 for all expense/GST/party/CHA ledgers,
	// while live mock Tally has ISBILLWISEON = Yes for them!
	staleLedgers := []string{
		"Warehouse Charges-LCL",
		"CGST Receivable",
		"SGST Receivable",
		"Ennore Cargo",
		"MANTHRA SHIPPING",
	}
	for _, name := range staleLedgers {
		if _, err := env.db.Exec(`
			INSERT INTO tally_ledger_cache (name, parent_group, is_billwise_on, synced_at)
			VALUES (?, 'Test', 0, '2026-10-01T00:00:00Z')
			ON CONFLICT(name) DO UPDATE SET is_billwise_on = 0`, name,
		); err != nil {
			t.Fatalf("seed stale cache ledger %q: %v", name, err)
		}
	}

	inv := env.createCHAInvoice("STALE-BW-01", "2026-11-19", "499A", "2026-11-23", 1000000)

	// Verify RunExpenseSafetyCheck on EXPENSE_BILL reports CanPush=true despite stale cache
	billReq := models.TallyExpensePushRequest{
		ExpenseInvoiceID: inv.ID,
		EntryKind:        tally.EntryKindExpenseBill,
		VoucherDate:      "2026-11-25",
	}
	billRep, err := env.svc.RunExpenseSafetyCheck(billReq)
	if err != nil {
		t.Fatalf("RunExpenseSafetyCheck(BILL) failed: %v", err)
	}
	if !billRep.CanPush {
		t.Fatalf("expected CanPush=true when live Tally ledgers are bill-wise despite stale cache, got blocking=%v", billRep.BlockingReasons)
	}

	// Push EXPENSE_BILL: must rebuild preview with live IsBillwiseOn=true and emit valid XML with RefNo + /TDS split
	billPushRes, err := env.svc.PushExpenseVoucher(billReq)
	if err != nil || billPushRes.Status != "PUSHED" {
		t.Fatalf("expected PushExpenseVoucher(BILL) with stale cache to succeed, got res=%+v err=%v", billPushRes, err)
	}

	// Push EXPENSE_CHA_REIMB: must also rebuild preview with live IsBillwiseOn=true and emit valid XML with Agst Ref + CHA /TDS split
	chaReq := models.TallyExpensePushRequest{
		ExpenseInvoiceID: inv.ID,
		EntryKind:        tally.EntryKindExpenseCHAReimb,
		VoucherDate:      "2026-11-25",
	}
	chaPushRes, err := env.svc.PushExpenseVoucher(chaReq)
	if err != nil || chaPushRes.Status != "PUSHED" {
		t.Fatalf("expected PushExpenseVoucher(CHA) with stale cache to succeed, got res=%+v err=%v", chaPushRes, err)
	}

	if len(capturedImportBodies) != 2 {
		t.Fatalf("expected 2 Import Data XML payloads, got %d", len(capturedImportBodies))
	}

	type parsedAlloc struct {
		Name     string `xml:"NAME"`
		BillType string `xml:"BILLTYPE"`
		Amount   string `xml:"AMOUNT"`
	}
	type parsedLedger struct {
		LedgerName      string        `xml:"LEDGERNAME"`
		Amount          string        `xml:"AMOUNT"`
		BillAllocations []parsedAlloc `xml:"BILLALLOCATIONS.LIST"`
	}
	type parsedVoucherEnv struct {
		Body struct {
			ImportData struct {
				RequestData struct {
					TallyMessage struct {
						Voucher struct {
							LedgerEntries []parsedLedger `xml:"ALLLEDGERENTRIES.LIST"`
						} `xml:"VOUCHER"`
					} `xml:"TALLYMESSAGE"`
				} `xml:"REQUESTDATA"`
			} `xml:"IMPORTDATA"`
		} `xml:"BODY"`
	}

	var billEnv parsedVoucherEnv
	if err := xml.Unmarshal([]byte(capturedImportBodies[0]), &billEnv); err != nil {
		t.Fatalf("unmarshal BILL XML: %v", err)
	}
	billEntries := billEnv.Body.ImportData.RequestData.TallyMessage.Voucher.LedgerEntries
	foundPartyTDS := false
	foundWarehouseAlloc := false
	for _, le := range billEntries {
		if le.LedgerName == "Warehouse Charges-LCL" && len(le.BillAllocations) == 1 && le.BillAllocations[0].Name == "SHP-99/01.10.26" {
			foundWarehouseAlloc = true
		}
		if le.LedgerName == "Ennore Cargo" && len(le.BillAllocations) == 2 &&
			le.BillAllocations[0].Name == "STALE-BW-01/19.11.26" && le.BillAllocations[0].Amount == "11800" &&
			le.BillAllocations[1].Name == "STALE-BW-01/19.11.26/TDS" && le.BillAllocations[1].Amount == "-200" {
			foundPartyTDS = true
		}
	}
	if !foundWarehouseAlloc || !foundPartyTDS {
		t.Fatalf("expected rebuilt BILL XML to include Warehouse New Ref and Ennore Cargo Gross+/TDS allocations, got entries=%+v", billEntries)
	}

	var chaEnv parsedVoucherEnv
	if err := xml.Unmarshal([]byte(capturedImportBodies[1]), &chaEnv); err != nil {
		t.Fatalf("unmarshal CHA XML: %v", err)
	}
	chaEntries := chaEnv.Body.ImportData.RequestData.TallyMessage.Voucher.LedgerEntries
	if len(chaEntries) != 2 || len(chaEntries[0].BillAllocations) != 2 || len(chaEntries[1].BillAllocations) != 2 {
		t.Fatalf("expected 2 CHA ledger entries each with 2 BILLALLOCATIONS.LIST, got %+v", chaEntries)
	}

	// Direct CheckExpenseLiveMastersAndBillwise call on an un-rebuilt stale preview (IsBillwiseOn=false, empty RefNo/BillAllocations)
	// MUST block instead of falsely passing when live Tally has ISBILLWISEON=Yes!
	client, err := tally.NewTallyClient(srv.URL, 2*time.Second, 2*time.Second)
	if err != nil {
		t.Fatalf("NewTallyClient: %v", err)
	}
	stalePreview := models.TallyVoucherPreview{
		EntryKind:   tally.EntryKindExpenseBill,
		VoucherType: "Expenses Journal",
		Lines: []models.TallyVoucherLine{
			{Ledger: "Warehouse Charges-LCL", DrCr: "Dr", AmountINR: 10000, IsBillwiseOn: false},
			{Ledger: "Ennore Cargo", RefNo: "STALE-BW-01/19.11.26", DrCr: "Cr", AmountINR: 9800, IsBillwiseOn: false, IsPartyLedger: true},
		},
	}
	chk, _, blk, _ := tally.CheckExpenseLiveMastersAndBillwise(context.Background(), client, "Test Import Company", &stalePreview)
	if chk.Passed || len(blk) != 2 {
		t.Fatalf("expected direct CheckExpenseLiveMastersAndBillwise on un-rebuilt stale preview to block both lines, got chk=%+v blk=%v", chk, blk)
	}
}

func TestPreviewExpenseVouchers_OfflineAndLivePendingBillReasons(t *testing.T) {
	env := setupExpenseTestEnv(t, "COMP-1")
	inv := env.createDirectInvoice(env.providerDirectID, "PREV-01", "2026-11-19", 1000000, false)

	// 1. Tally unreachable -> warning and PartyRefAutoReason clearly explain Tally Prime is offline/unreachable
	env.configureExpenseDefaults("http://127.0.0.1:1", true)
	offlinePrev, err := env.svc.PreviewExpenseVouchers(inv.ID)
	if err != nil {
		t.Fatalf("PreviewExpenseVouchers(offline) failed: %v", err)
	}
	if offlinePrev.Bill == nil {
		t.Fatalf("expected Bill preview in offline mode")
	}
	if !strings.Contains(offlinePrev.PartyRefAutoReason, "Tally Prime is offline or unreachable") {
		t.Fatalf("expected PartyRefAutoReason to explain unreachable Tally, got %q", offlinePrev.PartyRefAutoReason)
	}
	foundOfflineWarn := false
	for _, w := range offlinePrev.Bill.Warnings {
		if strings.Contains(w, "Tally Prime is offline or unreachable") && strings.Contains(w, "Check the vendor ledger for advances") {
			foundOfflineWarn = true
			break
		}
	}
	if !foundOfflineWarn {
		t.Fatalf("expected Bill.Warnings to explain unreachable Tally, got %v", offlinePrev.Bill.Warnings)
	}

	// 2. Tally online and FetchPendingBills succeeds with 0 pending bills -> no advance warning
	mockCfg := newDefaultExpenseMockTally()
	srv := startMockExpenseTallyServer(t, mockCfg)
	env.configureExpenseDefaults(srv.URL, true)

	onlinePrev, err := env.svc.PreviewExpenseVouchers(inv.ID)
	if err != nil {
		t.Fatalf("PreviewExpenseVouchers(online) failed: %v", err)
	}
	if onlinePrev.Bill == nil {
		t.Fatalf("expected Bill preview in online mode")
	}
	if !strings.Contains(onlinePrev.PartyRefAutoReason, "No pending Dr advance") {
		t.Fatalf("expected live PartyRefAutoReason, got %q", onlinePrev.PartyRefAutoReason)
	}
	for _, w := range onlinePrev.Bill.Warnings {
		if strings.Contains(w, "Check the vendor ledger for advances") {
			t.Fatalf("did not expect advance warning when Tally online returned pending bills, got %v", onlinePrev.Bill.Warnings)
		}
	}

	// 3. Tally online but FetchPendingBills returns an error -> warning includes lookup failure reason
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bBytes, _ := io.ReadAll(r.Body)
		body := string(bBytes)
		w.Header().Set("Content-Type", "application/xml")
		switch {
		case strings.Contains(body, "ImpMgrLoadedCompanies"):
			_, _ = w.Write([]byte(mockCfg.companiesXML))
		case strings.Contains(body, "ImpMgrPendingBills"):
			_, _ = w.Write([]byte(`<ENVELOPE><BODY><DATA><LINEERROR>Invalid collection</LINEERROR></DATA></BODY></ENVELOPE>`))
		default:
			_, _ = w.Write([]byte(`<ENVELOPE><BODY><DATA><COLLECTION></COLLECTION></DATA></BODY></ENVELOPE>`))
		}
	}))
	defer errSrv.Close()

	env.configureExpenseDefaults(errSrv.URL, true)
	errPrev, err := env.svc.PreviewExpenseVouchers(inv.ID)
	if err != nil {
		t.Fatalf("PreviewExpenseVouchers(errSrv) failed: %v", err)
	}
	foundLookupErr := false
	for _, w := range errPrev.Bill.Warnings {
		if strings.Contains(w, "Tally pending-bills lookup failed") {
			foundLookupErr = true
			break
		}
	}
	if !foundLookupErr {
		t.Fatalf("expected Bill.Warnings to include pending-bills lookup failure, got %v", errPrev.Bill.Warnings)
	}
}

func TestExpenseSafety_DisableCheck5AndCheck6Toggles(t *testing.T) {
	env := setupExpenseTestEnv(t, "COMP-1")
	inv := env.createDirectInvoice(env.providerDirectID, "TOG-01", "2026-11-19", 1000000, false)

	mockCfg := newDefaultExpenseMockTally()
	// Make ImpMgrJournalVouchers fail if called — Check 5 disabled MUST NOT call it!
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		body := string(bodyBytes)
		w.Header().Set("Content-Type", "application/xml")
		switch {
		case strings.Contains(body, "ImpMgrLoadedCompanies"):
			_, _ = w.Write([]byte(mockCfg.companiesXML))
		case strings.Contains(body, "ImpMgrLedgers"):
			_, _ = w.Write([]byte(mockCfg.ledgersXML))
		case strings.Contains(body, "ImpMgrVoucherTypes"):
			_, _ = w.Write([]byte(mockCfg.voucherTypesXML))
		case strings.Contains(body, "ImpMgrPendingBills"):
			_, _ = w.Write([]byte(`<ENVELOPE><BODY><DATA><COLLECTION></COLLECTION></DATA></BODY></ENVELOPE>`))
		case strings.Contains(body, "ImpMgrJournalVouchers"):
			mockCfg.mu.Lock()
			mockCfg.journalFetchCalls++
			mockCfg.mu.Unlock()
			_, _ = w.Write([]byte(`<ENVELOPE><BODY><DATA><LINEERROR>Should not be called</LINEERROR></DATA></BODY></ENVELOPE>`))
		default:
			_, _ = w.Write([]byte(`<ENVELOPE><BODY><DATA><COLLECTION></COLLECTION></DATA></BODY></ENVELOPE>`))
		}
	}))
	defer srv.Close()

	env.configureExpenseDefaults(srv.URL, true)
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
		ExpenseVoucherType:        "Expenses Journal",
		ExpenseCGSTLedger:         "CGST Receivable",
		ExpenseSGSTLedger:         "SGST Receivable",
		ExpenseIGSTLedger:         "IGST Receivable",
		ExpenseTDSLedger:          "TDS - Contract",
		ExpenseRoundOffLedger:     "Round Off",
		ExpenseDefaultVoucherDate: "TODAY",
		ExpenseLineRefSource:      "AUTO",
	})
	if err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	gotSettings, err := env.svc.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if gotSettings.LiveDuplicateCheckEnabled || gotSettings.AIFirewallEnabled {
		t.Fatalf("expected both toggles false, got dup=%v ai=%v", gotSettings.LiveDuplicateCheckEnabled, gotSettings.AIFirewallEnabled)
	}

	var dbDup, dbAI int
	if err := env.db.QueryRow(`SELECT live_duplicate_check_enabled, ai_firewall_enabled FROM tally_settings WHERE id = 1`).Scan(&dbDup, &dbAI); err != nil {
		t.Fatalf("query DB flags: %v", err)
	}
	if dbDup != 0 || dbAI != 0 {
		t.Fatalf("expected DB flags (0, 0), got (%d, %d)", dbDup, dbAI)
	}

	rep, err := env.svc.RunExpenseSafetyCheck(models.TallyExpensePushRequest{
		ExpenseInvoiceID: inv.ID,
		EntryKind:        tally.EntryKindExpenseBill,
		VoucherDate:      "2026-11-25",
	})
	if err != nil {
		t.Fatalf("RunExpenseSafetyCheck: %v", err)
	}
	if !rep.CanPush {
		t.Fatalf("expected CanPush=true when Check 5 & Check 6 are disabled, got blocking=%v", rep.BlockingReasons)
	}
	if mockCfg.journalFetchCalls != 0 {
		t.Fatalf("expected 0 journalFetchCalls when Check 5 is disabled, got %d", mockCfg.journalFetchCalls)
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

func TestExpenseSafety_Check5TightenedServiceProviderInvoiceDuplicate(t *testing.T) {
	env := setupExpenseTestEnv(t, "COMP-1")
	mockCfg := newDefaultExpenseMockTally()
	srv := startMockExpenseTallyServer(t, mockCfg)
	env.configureExpenseDefaults(srv.URL, true)

	// 1. Plain invoice number in bill allocation (no /DD.MM.YY) -> BLOCKED
	invPlain := env.createDirectInvoice(env.providerDirectID, "INV-PLAIN-10", "2026-10-15", 1000000, true)
	mockCfg.mu.Lock()
	mockCfg.journalVouchersXML = `<ENVELOPE><BODY><DATA><COLLECTION>
		<VOUCHER>
			<MASTERID>2001</MASTERID>
			<VOUCHERNUMBER>J-10</VOUCHERNUMBER>
			<VOUCHERTYPENAME>Journal</VOUCHERTYPENAME>
			<DATE>20261015</DATE>
			<ALLLEDGERENTRIES.LIST>
				<LEDGERNAME>CU Global Logistics</LEDGERNAME>
				<AMOUNT>11600.00</AMOUNT>
				<BILLALLOCATIONS.LIST>
					<NAME>INV-PLAIN-10</NAME>
					<BILLTYPE>New Ref</BILLTYPE>
					<AMOUNT>11800.00</AMOUNT>
				</BILLALLOCATIONS.LIST>
			</ALLLEDGERENTRIES.LIST>
		</VOUCHER>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	if res, err := env.svc.PushExpenseVoucher(models.TallyExpensePushRequest{
		ExpenseInvoiceID: invPlain.ID,
		EntryKind:        tally.EntryKindExpenseBill,
		VoucherDate:      "2026-10-16",
	}); err == nil || res.Status != "BLOCKED" || !strings.Contains(res.Message, "J-10") {
		t.Fatalf("expected plain invoice no in bill allocation to block naming J-10, got res=%+v err=%v", res, err)
	}

	// 2. Different date format / date suffix in bill allocation -> BLOCKED
	invDate := env.createDirectInvoice(env.providerDirectID, "INV-DATE-20", "2026-10-15", 1000000, true)
	mockCfg.mu.Lock()
	mockCfg.journalVouchersXML = `<ENVELOPE><BODY><DATA><COLLECTION>
		<VOUCHER>
			<MASTERID>2002</MASTERID>
			<VOUCHERNUMBER>J-20</VOUCHERNUMBER>
			<VOUCHERTYPENAME>Journal</VOUCHERTYPENAME>
			<DATE>20261016</DATE>
			<ALLLEDGERENTRIES.LIST>
				<LEDGERNAME>CU Global Logistics</LEDGERNAME>
				<AMOUNT>11600.00</AMOUNT>
				<BILLALLOCATIONS.LIST>
					<NAME>INV-DATE-20/16-10-2026</NAME>
					<BILLTYPE>New Ref</BILLTYPE>
					<AMOUNT>11800.00</AMOUNT>
				</BILLALLOCATIONS.LIST>
			</ALLLEDGERENTRIES.LIST>
		</VOUCHER>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	if res, err := env.svc.PushExpenseVoucher(models.TallyExpensePushRequest{
		ExpenseInvoiceID: invDate.ID,
		EntryKind:        tally.EntryKindExpenseBill,
		VoucherDate:      "2026-10-16",
	}); err == nil || res.Status != "BLOCKED" || !strings.Contains(res.Message, "J-20") {
		t.Fatalf("expected alternate date suffix in bill allocation to block naming J-20, got res=%+v err=%v", res, err)
	}

	// 3. Non-bill-wise ledger with invoice no only in <REFERENCE> -> BLOCKED + ScanTallyExpenseMatches REFERENCE_MATCH
	invRef := env.createDirectInvoice(env.providerDirectID, "INV-REF-30", "2026-10-15", 1000000, true)
	mockCfg.mu.Lock()
	mockCfg.journalVouchersXML = `<ENVELOPE><BODY><DATA><COLLECTION>
		<VOUCHER>
			<MASTERID>2003</MASTERID>
			<VOUCHERNUMBER>J-30</VOUCHERNUMBER>
			<VOUCHERTYPENAME>Journal</VOUCHERTYPENAME>
			<DATE>20261016</DATE>
			<REFERENCE>INV-REF-30</REFERENCE>
			<ALLLEDGERENTRIES.LIST>
				<LEDGERNAME>CU Global Logistics</LEDGERNAME>
				<AMOUNT>11600.00</AMOUNT>
			</ALLLEDGERENTRIES.LIST>
		</VOUCHER>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	if res, err := env.svc.PushExpenseVoucher(models.TallyExpensePushRequest{
		ExpenseInvoiceID: invRef.ID,
		EntryKind:        tally.EntryKindExpenseBill,
		VoucherDate:      "2026-10-16",
	}); err == nil || res.Status != "BLOCKED" || !strings.Contains(res.Message, "J-30") {
		t.Fatalf("expected <REFERENCE> match on Cr ledger to block naming J-30, got res=%+v err=%v", res, err)
	}

	scanMatches, err := env.svc.ScanTallyExpenseMatches([]string{invRef.ID})
	if err != nil {
		t.Fatalf("ScanTallyExpenseMatches(invRef): %v", err)
	}
	if len(scanMatches) != 1 || scanMatches[0].MatchedBy != "REFERENCE_MATCH" || scanMatches[0].TallyVoucherNumber != "J-30" {
		t.Fatalf("expected single REFERENCE_MATCH for J-30, got %+v", scanMatches)
	}

	// 4. Booked as Purchase voucher -> TDL filter includes Purchase and Push blocks
	invPur := env.createDirectInvoice(env.providerDirectID, "INV-PUR-40", "2026-10-15", 1000000, true)
	mockCfg.mu.Lock()
	mockCfg.journalVouchersXML = `<ENVELOPE><BODY><DATA><COLLECTION>
		<VOUCHER>
			<MASTERID>2004</MASTERID>
			<VOUCHERNUMBER>PUR-40</VOUCHERNUMBER>
			<VOUCHERTYPENAME>Purchase</VOUCHERTYPENAME>
			<DATE>20261016</DATE>
			<REFERENCE>INV-PUR-40</REFERENCE>
			<PARTYLEDGERNAME>CU Global Logistics</PARTYLEDGERNAME>
			<ALLLEDGERENTRIES.LIST>
				<LEDGERNAME>CU Global Logistics</LEDGERNAME>
				<AMOUNT>11600.00</AMOUNT>
			</ALLLEDGERENTRIES.LIST>
		</VOUCHER>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	if res, err := env.svc.PushExpenseVoucher(models.TallyExpensePushRequest{
		ExpenseInvoiceID: invPur.ID,
		EntryKind:        tally.EntryKindExpenseBill,
		VoucherDate:      "2026-10-16",
	}); err == nil || res.Status != "BLOCKED" || !strings.Contains(res.Message, "PUR-40") {
		t.Fatalf("expected Purchase voucher duplicate to block naming PUR-40, got res=%+v err=%v", res, err)
	}
	mockCfg.mu.Lock()
	lastReq := mockCfg.lastJournalFetchReq
	mockCfg.mu.Unlock()
	if !strings.Contains(lastReq, `$VoucherTypeName = &#34;Purchase&#34;`) && !strings.Contains(lastReq, `$VoucherTypeName = "Purchase"`) {
		t.Fatalf("expected outgoing TDL query to include Purchase voucher type, got:\n%s", lastReq)
	}

	// 5. False-positive guards:
	// 5a. Same invoice number on a DIFFERENT service provider ledger must NOT block
	// 5b. Numeric prefix "500" must NOT block "5000" or "500/2"
	invOtherProvider := env.createDirectInvoice(env.providerDirectID, "INV-SAME-50", "2026-10-15", 1000000, true)
	inv5000 := env.createDirectInvoice(env.providerDirectID, "5000", "2026-10-15", 1000000, true)
	inv500Slash2 := env.createDirectInvoice(env.providerDirectID, "500/2", "2026-10-15", 1000000, true)

	mockCfg.mu.Lock()
	mockCfg.journalVouchersXML = `<ENVELOPE><BODY><DATA><COLLECTION>
		<VOUCHER>
			<MASTERID>2005</MASTERID>
			<VOUCHERNUMBER>J-50</VOUCHERNUMBER>
			<VOUCHERTYPENAME>Journal</VOUCHERTYPENAME>
			<DATE>20261016</DATE>
			<REFERENCE>INV-SAME-50</REFERENCE>
			<ALLLEDGERENTRIES.LIST>
				<LEDGERNAME>Ennore Cargo</LEDGERNAME>
				<AMOUNT>11600.00</AMOUNT>
				<BILLALLOCATIONS.LIST>
					<NAME>INV-SAME-50</NAME>
					<BILLTYPE>New Ref</BILLTYPE>
					<AMOUNT>11800.00</AMOUNT>
				</BILLALLOCATIONS.LIST>
			</ALLLEDGERENTRIES.LIST>
		</VOUCHER>
		<VOUCHER>
			<MASTERID>2006</MASTERID>
			<VOUCHERNUMBER>J-500</VOUCHERNUMBER>
			<VOUCHERTYPENAME>Journal</VOUCHERTYPENAME>
			<DATE>20261016</DATE>
			<REFERENCE>500</REFERENCE>
			<ALLLEDGERENTRIES.LIST>
				<LEDGERNAME>CU Global Logistics</LEDGERNAME>
				<AMOUNT>11600.00</AMOUNT>
				<BILLALLOCATIONS.LIST>
					<NAME>500</NAME>
					<BILLTYPE>New Ref</BILLTYPE>
					<AMOUNT>11800.00</AMOUNT>
				</BILLALLOCATIONS.LIST>
			</ALLLEDGERENTRIES.LIST>
		</VOUCHER>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	for _, tc := range []struct {
		name string
		inv  models.ExpenseInvoice
	}{
		{"different_provider", invOtherProvider},
		{"numeric_5000", inv5000},
		{"suffix_500_2", inv500Slash2},
	} {
		res, err := env.svc.PushExpenseVoucher(models.TallyExpensePushRequest{
			ExpenseInvoiceID: tc.inv.ID,
			EntryKind:        tally.EntryKindExpenseBill,
			VoucherDate:      "2026-10-16",
		})
		if err != nil || res.Status != "PUSHED" {
			t.Fatalf("false-positive guard %s failed: expected PUSHED, got res=%+v err=%v", tc.name, res, err)
		}
	}

	// 5c. Shared CHA reimbursement invoice (377A) for Vendor Bill 1 must NOT block CHA reimb for distinct Vendor Bill 2
	chaInv2 := env.createCHAInvoice("VENDOR-BILL-2", "2026-10-15", "377A", "2026-10-14", 1000000)
	if _, err := env.svc.MarkExpenseManualDone(models.TallyExpenseManualDoneRequest{
		ExpenseInvoiceID:   chaInv2.ID,
		EntryKind:          tally.EntryKindExpenseBill,
		TallyVoucherNumber: "234",
		VoucherDate:        "2026-10-16",
	}); err != nil {
		t.Fatalf("MarkExpenseManualDone(chaInv2 BILL): %v", err)
	}
	mockCfg.mu.Lock()
	mockCfg.pendingBillsByLdg["Ennore Cargo"] = `<ENVELOPE><BODY><DATA><COLLECTION>
		<BILL NAME="VENDOR-BILL-2/15.10.26"><NAME>VENDOR-BILL-2/15.10.26</NAME><PARENT>Ennore Cargo</PARENT><BILLDATE>20261016</BILLDATE><CLOSINGBALANCE>11800.00 Cr</CLOSINGBALANCE></BILL>
		<BILL NAME="VENDOR-BILL-2/15.10.26/TDS"><NAME>VENDOR-BILL-2/15.10.26/TDS</NAME><PARENT>Ennore Cargo</PARENT><BILLDATE>20261016</BILLDATE><CLOSINGBALANCE>200.00 Dr</CLOSINGBALANCE></BILL>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.pendingBillsByLdg["MANTHRA SHIPPING"] = `<ENVELOPE><BODY><DATA><COLLECTION>
		<BILL NAME="377A/14.10.26"><NAME>377A/14.10.26</NAME><PARENT>MANTHRA SHIPPING</PARENT><BILLDATE>20261016</BILLDATE><CLOSINGBALANCE>51684.00 Cr</CLOSINGBALANCE></BILL>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.journalVouchersXML = `<ENVELOPE><BODY><DATA><COLLECTION>
		<VOUCHER>
			<MASTERID>2007</MASTERID>
			<VOUCHERNUMBER>233</VOUCHERNUMBER>
			<VOUCHERTYPENAME>Journal</VOUCHERTYPENAME>
			<DATE>20261016</DATE>
			<REFERENCE>VENDOR-BILL-1/10.10.26</REFERENCE>
			<ALLLEDGERENTRIES.LIST>
				<LEDGERNAME>Ennore Cargo</LEDGERNAME>
				<AMOUNT>-19518.00</AMOUNT>
				<BILLALLOCATIONS.LIST>
					<NAME>VENDOR-BILL-1/10.10.26</NAME>
					<BILLTYPE>Agst Ref</BILLTYPE>
					<AMOUNT>-19855.00</AMOUNT>
				</BILLALLOCATIONS.LIST>
			</ALLLEDGERENTRIES.LIST>
			<ALLLEDGERENTRIES.LIST>
				<LEDGERNAME>MANTHRA SHIPPING</LEDGERNAME>
				<AMOUNT>19518.00</AMOUNT>
				<BILLALLOCATIONS.LIST>
					<NAME>377A/14.10.26</NAME>
					<BILLTYPE>New Ref</BILLTYPE>
					<AMOUNT>19855.00</AMOUNT>
				</BILLALLOCATIONS.LIST>
			</ALLLEDGERENTRIES.LIST>
		</VOUCHER>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	chaRep, err := env.svc.RunExpenseSafetyCheck(models.TallyExpensePushRequest{
		ExpenseInvoiceID: chaInv2.ID,
		EntryKind:        tally.EntryKindExpenseCHAReimb,
		VoucherDate:      "2026-10-16",
	})
	if err != nil {
		t.Fatalf("RunExpenseSafetyCheck(chaInv2 CHA): %v", err)
	}
	if !chaRep.CanPush {
		t.Fatalf("expected shared CHA invoice 377A for distinct vendor bill to pass, got blocking=%v", chaRep.BlockingReasons)
	}

	// 6. Check 4 NEW fallback when Check 5 is disabled (bare invoice no in FetchPendingBills)
	invChk4 := env.createDirectInvoice(env.providerDirectID, "INV-CHK4-60", "2026-10-15", 1000000, true)
	if _, err := env.svc.SaveSettings(models.TallySettingsInput{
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
		ExpenseVoucherType:        "Expenses Journal",
		ExpenseCGSTLedger:         "CGST Receivable",
		ExpenseSGSTLedger:         "SGST Receivable",
		ExpenseIGSTLedger:         "IGST Receivable",
		ExpenseTDSLedger:          "TDS - Contract",
		ExpenseRoundOffLedger:     "Round Off",
		ExpenseDefaultVoucherDate: "TODAY",
		ExpenseLineRefSource:      "AUTO",
	}); err != nil {
		t.Fatalf("SaveSettings(disable Check 5): %v", err)
	}
	mockCfg.mu.Lock()
	mockCfg.pendingBillsByLdg["CU Global Logistics"] = `<ENVELOPE><BODY><DATA><COLLECTION>
		<BILL NAME="INV-CHK4-60"><NAME>INV-CHK4-60</NAME><PARENT>CU Global Logistics</PARENT><BILLDATE>20261015</BILLDATE><CLOSINGBALANCE>11800.00 Cr</CLOSINGBALANCE></BILL>
	</COLLECTION></DATA></BODY></ENVELOPE>`
	mockCfg.mu.Unlock()

	repChk4, err := env.svc.RunExpenseSafetyCheck(models.TallyExpensePushRequest{
		ExpenseInvoiceID: invChk4.ID,
		EntryKind:        tally.EntryKindExpenseBill,
		VoucherDate:      "2026-10-16",
	})
	if err != nil {
		t.Fatalf("RunExpenseSafetyCheck(Check 4 fallback): %v", err)
	}
	if repChk4.CanPush {
		t.Fatalf("expected Check 4 NEW fallback to block bare invoice INV-CHK4-60 when Check 5 is disabled")
	}
}
