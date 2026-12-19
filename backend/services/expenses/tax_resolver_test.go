package expenses_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/expenses"
)

type gstFixture struct {
	GSTINValidationCases []struct {
		Name          string `json:"name"`
		GSTIN         string `json:"gstin"`
		Valid         bool   `json:"valid"`
		ExpectedState string `json:"expectedState"`
	} `json:"gstinValidationCases"`
	TaxResolutionCases []struct {
		Name    string `json:"name"`
		Company struct {
			GSTIN string `json:"gstin"`
			State string `json:"state"`
		} `json:"company"`
		Provider struct {
			GSTIN        string `json:"gstin"`
			State        string `json:"state"`
			GSTTreatment string `json:"gstTreatment"`
		} `json:"provider"`
		ExpenseType struct {
			ID                string `json:"id"`
			Name              string `json:"name"`
			DefaultCGSTRateBP int64  `json:"defaultCgstRateBp"`
			DefaultSGSTRateBP int64  `json:"defaultSgstRateBp"`
			DefaultIGSTRateBP int64  `json:"defaultIgstRateBp"`
			DefaultTDSRateBP  int64  `json:"defaultTdsRateBp"`
		} `json:"expenseType"`
		Expected struct {
			SupplyType string `json:"supplyType"`
			CGSTBP     int64  `json:"cgstBp"`
			SGSTBP     int64  `json:"sgstBp"`
			IGSTBP     int64  `json:"igstBp"`
			TDSBP      int64  `json:"tdsBp"`
		} `json:"expected"`
	} `json:"taxResolutionCases"`
}

func loadGSTFixture(t *testing.T) gstFixture {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "gst_resolution_cases.json"))
	if err != nil {
		t.Fatalf("read shared GST fixture: %v", err)
	}
	var fx gstFixture
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatalf("parse shared GST fixture: %v", err)
	}
	return fx
}

func TestGSTINValidationFixture(t *testing.T) {
	fx := loadGSTFixture(t)
	for _, tc := range fx.GSTINValidationCases {
		t.Run(tc.Name, func(t *testing.T) {
			err := expenses.ValidateGSTINWithCheckDigit(tc.GSTIN)
			if tc.Valid && err != nil {
				t.Fatalf("expected valid GSTIN %q, got error: %v", tc.GSTIN, err)
			}
			if !tc.Valid && err == nil {
				t.Fatalf("expected invalid GSTIN %q to fail validation", tc.GSTIN)
			}
			st, ok := expenses.StateFromGSTIN(tc.GSTIN)
			if tc.ExpectedState != "" && (!ok || st != tc.ExpectedState) {
				t.Fatalf("StateFromGSTIN(%q) = (%q, %v), want (%q, true)", tc.GSTIN, st, ok, tc.ExpectedState)
			}
			if tc.ExpectedState == "" && ok {
				t.Fatalf("StateFromGSTIN(%q) = (%q, true), want empty/false", tc.GSTIN, st)
			}
		})
	}
}

func TestTaxResolverFixture(t *testing.T) {
	fx := loadGSTFixture(t)
	for _, tc := range fx.TaxResolutionCases {
		t.Run(tc.Name, func(t *testing.T) {
			et := models.ExpenseType{
				ID:                tc.ExpenseType.ID,
				Name:              tc.ExpenseType.Name,
				DefaultCGSTRateBP: tc.ExpenseType.DefaultCGSTRateBP,
				DefaultSGSTRateBP: tc.ExpenseType.DefaultSGSTRateBP,
				DefaultIGSTRateBP: tc.ExpenseType.DefaultIGSTRateBP,
				DefaultTDSRateBP:  tc.ExpenseType.DefaultTDSRateBP,
			}
			sp := models.ServiceProvider{
				GSTIN:        tc.Provider.GSTIN,
				State:        tc.Provider.State,
				GSTTreatment: tc.Provider.GSTTreatment,
			}
			got := expenses.ResolveLineTaxRates(et, sp, tc.Company.GSTIN, tc.Company.State)
			if got.SupplyType != tc.Expected.SupplyType ||
				got.CGSTRateBP != tc.Expected.CGSTBP ||
				got.SGSTRateBP != tc.Expected.SGSTBP ||
				got.IGSTRateBP != tc.Expected.IGSTBP ||
				got.TDSRateBP != tc.Expected.TDSBP {
				t.Fatalf("ResolveLineTaxRates mismatch: got=%+v want=%+v", got, tc.Expected)
			}
		})
	}
}

func TestTaxResolverServiceAndProviderValidation(t *testing.T) {
	rt := setupExpenseEnv(t)

	if _, err := rt.DB.DB().Exec(`UPDATE company_profile SET gstin = '33AAACI1234F1Z9', state = 'Tamil Nadu'`); err != nil {
		t.Fatalf("set company_profile gstin: %v", err)
	}

	// Reject bad check digit GSTIN
	if _, err := rt.Expenses.CreateServiceProvider(models.ServiceProviderInput{
		Name:         "Bad Check Digit Co",
		GSTIN:        "33ANGPK4730Q1Z0",
		GSTTreatment: "AUTO",
	}); err == nil {
		t.Fatalf("expected invalid check digit GSTIN to be rejected")
	}

	// Reject blank GSTIN for explicit AUTO / EXEMPT / RCM
	for _, tr := range []string{"AUTO", "EXEMPT", "RCM"} {
		if _, err := rt.Expenses.CreateServiceProvider(models.ServiceProviderInput{
			Name:         "Blank GSTIN " + tr,
			GSTTreatment: tr,
		}); err == nil {
			t.Fatalf("expected blank GSTIN to be rejected for gstTreatment=%s", tr)
		}
	}

	// Allow blank GSTIN for legacy "", UNREGISTERED, OVERSEAS
	legacySP, err := rt.Expenses.CreateServiceProvider(models.ServiceProviderInput{
		Name:  "Legacy Blank Co",
		State: "Tamilnadu",
	})
	if err != nil {
		t.Fatalf("legacy blank GSTIN create failed: %v", err)
	}
	if legacySP.GSTTreatment != "AUTO" {
		t.Fatalf("expected default GSTTreatment=AUTO, got %q", legacySP.GSTTreatment)
	}

	unregSP, err := rt.Expenses.CreateServiceProvider(models.ServiceProviderInput{
		Name:         "Unregistered Vendor",
		State:        "Tamil Nadu",
		GSTTreatment: "UNREGISTERED",
	})
	if err != nil {
		t.Fatalf("unregistered blank GSTIN create failed: %v", err)
	}

	overseasSP, err := rt.Expenses.CreateServiceProvider(models.ServiceProviderInput{
		Name:         "Overseas Agent",
		GSTTreatment: "OVERSEAS",
	})
	if err != nil {
		t.Fatalf("overseas blank GSTIN create failed: %v", err)
	}

	// Create provider with valid 07 GSTIN and wrong free-text state -> derives Delhi
	cuSP, err := rt.Expenses.CreateServiceProvider(models.ServiceProviderInput{
		Name:         "CU Global Logistics",
		GSTIN:        "07AAJCC7180M1Z5",
		State:        "South West Delhi",
		GSTTreatment: "AUTO",
	})
	if err != nil {
		t.Fatalf("create CU Global failed: %v", err)
	}
	if cuSP.State != "Delhi" {
		t.Fatalf("expected state derived from GSTIN '07' to be 'Delhi', got %q", cuSP.State)
	}

	// UpdateServiceProvider to 33 GSTIN -> derives Tamil Nadu and records old state in audit log
	updatedCU, err := rt.Expenses.UpdateServiceProvider(cuSP.ID, models.ServiceProviderInput{
		Name:         cuSP.Name,
		GSTIN:        "33ANGPK4730Q1ZP",
		State:        "Delhi",
		GSTTreatment: "AUTO",
	})
	if err != nil {
		t.Fatalf("update provider failed: %v", err)
	}
	if updatedCU.State != "Tamil Nadu" {
		t.Fatalf("expected updated state 'Tamil Nadu', got %q", updatedCU.State)
	}
	var oldPayload string
	if err := rt.DB.DB().QueryRow(`SELECT COALESCE(before_json,'') FROM audit_logs WHERE table_name='service_providers' AND row_id=? AND action='UPDATE' ORDER BY rowid DESC LIMIT 1`, cuSP.ID).Scan(&oldPayload); err != nil {
		t.Fatalf("query audit_logs: %v", err)
	}
	if !strings.Contains(oldPayload, "Delhi") {
		t.Fatalf("expected old state 'Delhi' in audit_log old_values, got %q", oldPayload)
	}

	// Restore CU Global back to 07 for resolution test
	cuSP, err = rt.Expenses.UpdateServiceProvider(cuSP.ID, models.ServiceProviderInput{
		Name:         cuSP.Name,
		GSTIN:        "07AAJCC7180M1Z5",
		GSTTreatment: "AUTO",
	})
	if err != nil {
		t.Fatalf("restore CU Global failed: %v", err)
	}

	// ExpenseType validation: reject odd IGST bp and mismatched CGST/SGST
	if _, err := rt.Expenses.CreateExpenseType(models.ExpenseTypeInput{
		Name:              "Bad Odd IGST",
		DefaultIGSTRateBP: 1801,
		IsActive:          true,
	}); err == nil {
		t.Fatalf("expected odd IGST bp 1801 to be rejected")
	}
	if _, err := rt.Expenses.CreateExpenseType(models.ExpenseTypeInput{
		Name:              "Bad Split GST",
		DefaultCGSTRateBP: 900,
		DefaultSGSTRateBP: 600,
		IsActive:          true,
	}); err == nil {
		t.Fatalf("expected CGST != SGST to be rejected")
	}

	etClr, err := rt.Expenses.CreateExpenseType(models.ExpenseTypeInput{
		Name:              "Clearing Head",
		DefaultCGSTRateBP: 900,
		DefaultSGSTRateBP: 900,
		DefaultTDSRateBP:  200,
		IsActive:          true,
	})
	if err != nil {
		t.Fatalf("create etClr: %v", err)
	}
	etFrt, err := rt.Expenses.CreateExpenseType(models.ExpenseTypeInput{
		Name:              "Freight Head",
		DefaultIGSTRateBP: 1800,
		DefaultTDSRateBP:  200,
		IsActive:          true,
	})
	if err != nil {
		t.Fatalf("create etFrt: %v", err)
	}

	// ResolveExpenseTaxDefaults for inter-state provider (CU Global 07 vs Company 33)
	interRes, err := rt.Expenses.ResolveExpenseTaxDefaults(cuSP.ID, []string{etClr.ID, etFrt.ID})
	if err != nil {
		t.Fatalf("ResolveExpenseTaxDefaults inter failed: %v", err)
	}
	if interRes.SupplyType != "inter" {
		t.Fatalf("expected supplyType=inter, got %+v", interRes)
	}
	if r := interRes.Rates[etClr.ID]; r.CGSTRateBP != 0 || r.SGSTRateBP != 0 || r.IGSTRateBP != 1800 {
		t.Fatalf("expected clearing head on inter-state to be 0/0/1800, got %+v", r)
	}
	if r := interRes.Rates[etFrt.ID]; r.CGSTRateBP != 0 || r.SGSTRateBP != 0 || r.IGSTRateBP != 1800 {
		t.Fatalf("expected freight head on inter-state to be 0/0/1800, got %+v", r)
	}

	// ResolveExpenseTaxDefaults for legacy blank-GSTIN provider with Tamilnadu -> intra
	intraRes, err := rt.Expenses.ResolveExpenseTaxDefaults(legacySP.ID, []string{etFrt.ID})
	if err != nil {
		t.Fatalf("ResolveExpenseTaxDefaults legacy intra failed: %v", err)
	}
	if intraRes.SupplyType != "intra" {
		t.Fatalf("expected supplyType=intra via Tamilnadu fallback, got %+v", intraRes)
	}
	if r := intraRes.Rates[etFrt.ID]; r.CGSTRateBP != 900 || r.SGSTRateBP != 900 || r.IGSTRateBP != 0 {
		t.Fatalf("expected freight head on intra-state to be 900/900/0, got %+v", r)
	}

	// ResolveExpenseTaxDefaults for UNREGISTERED and OVERSEAS -> 0/0/0
	unregRes, err := rt.Expenses.ResolveExpenseTaxDefaults(unregSP.ID, []string{etClr.ID})
	if err != nil {
		t.Fatalf("ResolveExpenseTaxDefaults unreg failed: %v", err)
	}
	if unregRes.SupplyType != "exempt" || unregRes.Rates[etClr.ID].CGSTRateBP != 0 || unregRes.Rates[etClr.ID].IGSTRateBP != 0 {
		t.Fatalf("expected unregistered to resolve exempt 0/0/0, got %+v", unregRes)
	}
	ovRes, err := rt.Expenses.ResolveExpenseTaxDefaults(overseasSP.ID, []string{etFrt.ID})
	if err != nil {
		t.Fatalf("ResolveExpenseTaxDefaults overseas failed: %v", err)
	}
	if ovRes.SupplyType != "overseas" || ovRes.Rates[etFrt.ID].IGSTRateBP != 0 {
		t.Fatalf("expected overseas to resolve 0/0/0, got %+v", ovRes)
	}
}

func TestImportBulkCSVSupplyType(t *testing.T) {
	rt := setupExpenseEnv(t)

	if _, err := rt.DB.DB().Exec(`UPDATE company_profile SET gstin = '33AAACI1234F1Z9', state = 'Tamil Nadu'`); err != nil {
		t.Fatalf("set company_profile gstin: %v", err)
	}

	sup, err := rt.Suppliers.Create(models.SupplierInput{
		SupplierName: "Global Supplier",
		ShortName:    "GLOB",
		Country:      "USA",
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}
	sh, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "SHP-CSV-TAX-1",
		InvoiceDate:     "2026-08-01",
		GoodsCategory:   "Machinery",
		InvoiceValue:    1000,
		InvoiceCurrency: "USD",
		Incoterm:        "FOB",
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}

	cuSP, err := rt.Expenses.CreateServiceProvider(models.ServiceProviderInput{
		Name:         "CU Global CSV",
		GSTIN:        "07AAJCC7180M1Z5",
		GSTTreatment: "AUTO",
	})
	if err != nil {
		t.Fatalf("create CU Global: %v", err)
	}
	manthraSP, err := rt.Expenses.CreateServiceProvider(models.ServiceProviderInput{
		Name:         "MANTHRA CSV",
		GSTIN:        "33ANGPK4730Q1ZP",
		GSTTreatment: "AUTO",
	})
	if err != nil {
		t.Fatalf("create MANTHRA: %v", err)
	}

	_, err = rt.Expenses.CreateExpenseType(models.ExpenseTypeInput{
		Name:              "Customs Clearance CSV",
		DefaultCGSTRateBP: 900,
		DefaultSGSTRateBP: 900,
		DefaultTDSRateBP:  200,
		IsActive:          true,
	})
	if err != nil {
		t.Fatalf("create et1: %v", err)
	}
	_, err = rt.Expenses.CreateExpenseType(models.ExpenseTypeInput{
		Name:              "Ocean Freight CSV",
		DefaultIGSTRateBP: 1800,
		DefaultTDSRateBP:  200,
		IsActive:          true,
	})
	if err != nil {
		t.Fatalf("create et2: %v", err)
	}

	// Blank CGST/SGST/IGST columns -> auto-resolved from company + provider GSTIN
	csvData := "Expense Type,Service Provider,Invoice No,Invoice Date,Amount,CGST Amount,SGST Amount,IGST Amount,TDS Amount,Remarks\n" +
		"Customs Clearance CSV,CU Global CSV,CU-100,2026-08-05,10000,,,,,\n" +
		"Ocean Freight CSV,MANTHRA CSV,MAN-200,2026-08-06,10000,,,,,\n"

	res, err := rt.Expenses.ImportBulkCSV(sh.ID, csvData)
	if err != nil {
		t.Fatalf("ImportBulkCSV failed: %v", err)
	}
	if res.ImportedRows != 2 || res.SkippedRows != 0 {
		t.Fatalf("expected 2 imported rows, got %+v", res)
	}

	invoices, err := rt.Expenses.ListExpenseInvoices(sh.ID, "")
	if err != nil {
		t.Fatalf("ListExpenseInvoices failed: %v", err)
	}
	if len(invoices) != 2 {
		t.Fatalf("expected 2 invoices, got %d", len(invoices))
	}
	for _, inv := range invoices {
		switch inv.ServiceProviderID {
		case cuSP.ID:
			if inv.TotalIGSTPaise != 180000 || inv.TotalCGSTPaise != 0 || inv.TotalSGSTPaise != 0 {
				t.Fatalf("expected CU Global invoice to resolve IGST=180000 paise, got %+v", inv)
			}
		case manthraSP.ID:
			if inv.TotalCGSTPaise != 90000 || inv.TotalSGSTPaise != 90000 || inv.TotalIGSTPaise != 0 {
				t.Fatalf("expected MANTHRA invoice to resolve CGST=90000 SGST=90000 paise, got %+v", inv)
			}
		default:
			t.Fatalf("unexpected service provider %s", inv.ServiceProviderID)
		}
	}
}
