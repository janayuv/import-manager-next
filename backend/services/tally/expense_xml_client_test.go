package tally

import (
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/janayuv/import-manager-next/backend/models"
)

func goldenExpenseInputs() []struct {
	name       string
	goldenFile string
	input      ExpenseMapperInput
} {
	manthraMapping := models.TallyServiceProviderMapping{
		ServiceProviderID: "SP-MANTHRA",
		TallyLedgerName:   "MANTHRA SHIPPING",
		LineRefSource:     RefSourceInherit,
	}

	return []struct {
		name       string
		goldenFile string
		input      ExpenseMapperInput
	}{
		{
			name:       "Vch431_ExpenseBill",
			goldenFile: "golden_expense_bill.xml",
			input: ExpenseMapperInput{
				CompanyID:       "COMP-1",
				EntryKind:       EntryKindExpenseBill,
				NumberingMethod: "Automatic",
				Today:           "2026-11-25",
				Invoice: models.ExpenseInvoice{
					ID:                      "INV-431",
					ShipmentID:              "SH-431",
					ServiceProviderID:       "SP-ENNORE",
					InvoiceNo:               "I24SL1126/071705",
					InvoiceDate:             "2026-11-19",
					Currency:                "INR",
					IsPaidByClearingAgent:   true,
					ClearingAgentID:         "SP-MANTHRA",
					CHAReimburseInvoiceNo:   "482A",
					CHAReimburseInvoiceDate: "2026-11-23",
					TotalAmountPaise:        5389178,
					NetAmountPaise:          5297836,
					Lines: []models.ExpenseLine{
						makeExpenseLine("L1", "ET-WH", "Warehouse", 4567100, 411039, 411039, 0, 91342, 200, false),
					},
				},
				Shipment: models.Shipment{
					ID:            "SH-431",
					InvoiceNumber: "ICKK-CHEN261014",
					InvoiceDate:   "2026-10-14",
					ShipmentMode:  "LCL",
				},
				Supplier: models.Supplier{ShortName: "INZI"},
				Settings: defaultExpenseSettings(),
				ProviderMapping: models.TallyServiceProviderMapping{
					ServiceProviderID: "SP-ENNORE",
					TallyLedgerName:   "Ennore Cargo",
				},
				ClearingAgentMapping: manthraMapping,
				ExpenseTypeMappings: []models.TallyExpenseTypeMapping{
					{ExpenseTypeID: "ET-WH", ShipmentMode: "LCL", TallyExpenseLedger: "Warehouse Charges-LCL"},
				},
				PartyBillsLoaded: true,
				CHABillsLoaded:   true,
			},
		},
		{
			name:       "Vch623_ExpenseBillMixed",
			goldenFile: "golden_expense_bill_mixed.xml",
			input: ExpenseMapperInput{
				CompanyID:       "COMP-1",
				EntryKind:       EntryKindExpenseBill,
				NumberingMethod: "Automatic",
				Today:           "2026-10-31",
				Invoice: models.ExpenseInvoice{
					ID:                "INV-623",
					ShipmentID:        "SH-623",
					ServiceProviderID: "SP-MANTHRA",
					InvoiceNo:         "436",
					InvoiceDate:       "2026-10-31",
					Currency:          "INR",
					TotalAmountPaise:  602980,
					NetAmountPaise:    592760,
					Lines: []models.ExpenseLine{
						makeExpenseLine("L1", "ET-CF", "C&F", 215000, 19350, 19350, 0, 4300, 200, false),
						makeExpenseLine("L2", "ET-WH", "Warehouse", 46000, 4140, 4140, 0, 920, 200, false),
						makeExpenseLine("L3", "ET-TR", "Transport", 250000, 22500, 22500, 0, 5000, 200, false),
					},
				},
				Shipment: models.Shipment{
					ID:            "SH-623",
					InvoiceNumber: "AIR-SHIP-1",
					InvoiceDate:   "2026-10-25",
					ShipmentMode:  "Air",
				},
				Supplier:        models.Supplier{ShortName: "BS TECHNICS"},
				Settings:        defaultExpenseSettings(),
				ProviderMapping: manthraMapping,
				ExpenseTypeMappings: []models.TallyExpenseTypeMapping{
					{ExpenseTypeID: "ET-CF", ShipmentMode: "Air", TallyExpenseLedger: "Clearing&Forwarding-Air"},
					{ExpenseTypeID: "ET-WH", ShipmentMode: "Air", TallyExpenseLedger: "Warehouse Charges-Air"},
					{ExpenseTypeID: "ET-TR", ShipmentMode: "Air", TallyExpenseLedger: "Transport Charges-Air"},
				},
				LedgerBillwise: map[string]bool{
					"Clearing&Forwarding-Air": false,
					"Warehouse Charges-Air":   true,
					"Transport Charges-Air":   true,
					"CGST Receivable":         true,
					"SGST Receivable":         true,
					"TDS - Contract":          false,
					"MANTHRA SHIPPING":        true,
				},
				PartyBillsLoaded: true,
			},
		},
		{
			name:       "Vch432_ExpenseCHAReimb",
			goldenFile: "golden_expense_cha_reimb.xml",
			input: ExpenseMapperInput{
				CompanyID:       "COMP-1",
				EntryKind:       EntryKindExpenseCHAReimb,
				NumberingMethod: "Automatic",
				Today:           "2026-11-25",
				Invoice: models.ExpenseInvoice{
					ID:                      "INV-431",
					ShipmentID:              "SH-431",
					ServiceProviderID:       "SP-ENNORE",
					InvoiceNo:               "I24SL1126/071705",
					InvoiceDate:             "2026-11-19",
					Currency:                "INR",
					IsPaidByClearingAgent:   true,
					ClearingAgentID:         "SP-MANTHRA",
					CHAReimburseInvoiceNo:   "482A",
					CHAReimburseInvoiceDate: "2026-11-23",
					TotalAmountPaise:        5389178,
					NetAmountPaise:          5297836,
					Lines: []models.ExpenseLine{
						makeExpenseLine("L1", "ET-WH", "Warehouse", 4567100, 411039, 411039, 0, 91342, 200, false),
					},
				},
				Shipment: models.Shipment{
					ID:            "SH-431",
					InvoiceNumber: "ICKK-CHEN261014",
					InvoiceDate:   "2026-10-14",
					ShipmentMode:  "LCL",
				},
				Supplier: models.Supplier{ShortName: "INZI"},
				Settings: defaultExpenseSettings(),
				ProviderMapping: models.TallyServiceProviderMapping{
					ServiceProviderID: "SP-ENNORE",
					TallyLedgerName:   "Ennore Cargo",
				},
				ClearingAgentMapping: manthraMapping,
				ExpenseTypeMappings: []models.TallyExpenseTypeMapping{
					{ExpenseTypeID: "ET-WH", ShipmentMode: "LCL", TallyExpenseLedger: "Warehouse Charges-LCL"},
				},
				PartyBillsLoaded: true,
				CHABillsLoaded:   true,
			},
		},
		{
			name:       "Vch233_ExpenseCHAAgst",
			goldenFile: "golden_expense_cha_agst.xml",
			input: ExpenseMapperInput{
				CompanyID:       "COMP-1",
				EntryKind:       EntryKindExpenseCHAReimb,
				NumberingMethod: "Automatic",
				Today:           "2026-10-16",
				Invoice: models.ExpenseInvoice{
					ID:                      "INV-232",
					ShipmentID:              "SH-230",
					ServiceProviderID:       "SP-TT",
					InvoiceNo:               "MAAGILI260900290",
					InvoiceDate:             "2026-09-15",
					Currency:                "INR",
					IsPaidByClearingAgent:   true,
					ClearingAgentID:         "SP-MANTHRA",
					CHAReimburseInvoiceNo:   "377A",
					CHAReimburseInvoiceDate: "2026-10-14",
					TotalAmountPaise:        1985586,
					NetAmountPaise:          1951932,
					Lines: []models.ExpenseLine{
						makeExpenseLine("L1", "ET-LCL", "LCL Charges", 1682700, 151443, 151443, 0, 33654, 200, false),
					},
				},
				Shipment: models.Shipment{
					ID:            "SH-230",
					InvoiceNumber: "DEVP/INZI260730-01",
					InvoiceDate:   "2026-07-30",
					ShipmentMode:  "LCL",
				},
				Supplier: models.Supplier{ShortName: "DEVP"},
				Settings: defaultExpenseSettings(),
				ProviderMapping: models.TallyServiceProviderMapping{
					ServiceProviderID: "SP-TT",
					TallyLedgerName:   "TOTAL TRANSPORT",
				},
				ClearingAgentMapping: manthraMapping,
				ExpenseTypeMappings: []models.TallyExpenseTypeMapping{
					{ExpenseTypeID: "ET-LCL", ShipmentMode: "", TallyExpenseLedger: "LCL Charges"},
				},
				PartyBillsLoaded: true,
				CHABillsLoaded:   true,
				PendingCHABills: []TallyPendingBill{
					{Name: "377A/14.10.26", PendingRupees: 51684, IsDebit: false},
					{Name: "377A/14.10.26/TDS", PendingRupees: 876, IsDebit: true},
				},
			},
		},
		{
			name:       "Vch57_ExpensePartyAgst",
			goldenFile: "golden_expense_party_agst.xml",
			input: ExpenseMapperInput{
				CompanyID:       "COMP-1",
				EntryKind:       EntryKindExpenseBill,
				NumberingMethod: "Automatic",
				Today:           "2026-11-02",
				Invoice: models.ExpenseInvoice{
					ID:                "INV-57",
					ShipmentID:        "SH-57",
					ServiceProviderID: "SP-JARK",
					InvoiceNo:         "MAASI26-27-09019",
					InvoiceDate:       "2026-10-14",
					Currency:          "INR",
					TotalAmountPaise:  3233908,
					NetAmountPaise:    3179096,
					Lines: []models.ExpenseLine{
						makeExpenseLine("L1", "ET-LCL", "LCL Charges", 2740600, 246654, 246654, 0, 54812, 200, false),
					},
				},
				Shipment: models.Shipment{
					ID:            "SH-57",
					InvoiceNumber: "BS-IZ260908L",
					InvoiceDate:   "2026-09-08",
					ShipmentMode:  "LCL",
				},
				Supplier: models.Supplier{ShortName: "BS TECHNICS"},
				Settings: defaultExpenseSettings(),
				ProviderMapping: models.TallyServiceProviderMapping{
					ServiceProviderID: "SP-JARK",
					TallyLedgerName:   "J-ARK GLOBAL",
				},
				ExpenseTypeMappings: []models.TallyExpenseTypeMapping{
					{ExpenseTypeID: "ET-LCL", ShipmentMode: "", TallyExpenseLedger: "LCL Charges"},
				},
				PartyBillsLoaded: true,
				PendingPartyBills: []TallyPendingBill{
					{Name: "maasi26-27-09019/14.10.26", PendingRupees: 32340, IsDebit: true},
				},
			},
		},
	}
}

func TestBuildCreateVoucherXML_MultiBillAllocations(t *testing.T) {
	fixtures := goldenExpenseInputs()

	// 1. EXPENSE_BILL multi-allocation party line (Net +Cr with +Gross and -TDS) + Manual voucher number
	billIn := fixtures[0].input
	billIn.NumberingMethod = "Manual"
	billIn.VoucherNumberOverride = "431"
	billPrev, err := BuildExpenseVoucherPreview(billIn)
	if err != nil {
		t.Fatalf("BuildExpenseVoucherPreview(BILL) error: %v", err)
	}
	billXML, err := BuildCreateVoucherXML("Test Import Company", billPrev, false)
	if err != nil {
		t.Fatalf("BuildCreateVoucherXML(BILL) error: %v", err)
	}

	var env tallyImportEnvelope
	if err := xml.Unmarshal(billXML, &env); err != nil {
		t.Fatalf("invalid XML for BILL: %v\n%s", err, string(billXML))
	}
	v := env.Body.ImportData.RequestData.TallyMessage.Voucher
	if v.Date != "20261125" || v.EffectiveDate != "20261125" || v.ReferenceDate != "20261125" {
		t.Fatalf("expected DATE/EFFECTIVEDATE/REFERENCEDATE=20261125 (not InvoiceDate 20261119), got %s / %s / %s", v.Date, v.EffectiveDate, v.ReferenceDate)
	}
	if v.VoucherNumber != "431" {
		t.Fatalf("expected VOUCHERNUMBER=431 for explicit Manual override, got %q", v.VoucherNumber)
	}
	if v.PartyLedgerName != "Ennore Cargo" {
		t.Fatalf("expected PARTYLEDGERNAME=Ennore Cargo, got %q", v.PartyLedgerName)
	}

	partyEntry := v.LedgerEntries[len(v.LedgerEntries)-1]
	if partyEntry.LedgerName != "Ennore Cargo" || partyEntry.IsPartyLedger != "Yes" || partyEntry.IsDeemedPositive != "No" || partyEntry.Amount != "52978" {
		t.Fatalf("unexpected party ledger entry: %+v", partyEntry)
	}
	if len(partyEntry.BillAllocations) != 2 {
		t.Fatalf("expected 2 BILLALLOCATIONS.LIST on party entry, got %d (%+v)", len(partyEntry.BillAllocations), partyEntry.BillAllocations)
	}
	if partyEntry.BillAllocations[0].Name != "I24SL1126/071705/19.11.26" || partyEntry.BillAllocations[0].BillType != "New Ref" || partyEntry.BillAllocations[0].Amount != "53891" {
		t.Fatalf("unexpected party gross allocation: %+v", partyEntry.BillAllocations[0])
	}
	if partyEntry.BillAllocations[1].Name != "I24SL1126/071705/19.11.26/TDS" || partyEntry.BillAllocations[1].BillType != "New Ref" || partyEntry.BillAllocations[1].Amount != "-913" {
		t.Fatalf("unexpected party TDS allocation: %+v", partyEntry.BillAllocations[1])
	}

	// Ensure no <ISDEEMEDPOSITIVE> exists inside any <BILLALLOCATIONS.LIST>
	billXMLStr := string(billXML)
	if !strings.Contains(billXMLStr, "<BILLALLOCATIONS.LIST>") {
		t.Fatalf("expected <BILLALLOCATIONS.LIST> in XML")
	}
	for _, part := range strings.Split(billXMLStr, "<BILLALLOCATIONS.LIST>")[1:] {
		end := strings.Index(part, "</BILLALLOCATIONS.LIST>")
		if end >= 0 && strings.Contains(part[:end], "<ISDEEMEDPOSITIVE>") {
			t.Fatalf("unexpected <ISDEEMEDPOSITIVE> inside <BILLALLOCATIONS.LIST>: %s", part[:end])
		}
	}

	// 2. EXPENSE_CHA_REIMB (Dr Vendor Agst Ref + Cr CHA)
	chaPrev, err := BuildExpenseVoucherPreview(fixtures[2].input)
	if err != nil {
		t.Fatalf("BuildExpenseVoucherPreview(CHA) error: %v", err)
	}
	chaXML, err := BuildCreateVoucherXML("Test Import Company", chaPrev, false)
	if err != nil {
		t.Fatalf("BuildCreateVoucherXML(CHA) error: %v", err)
	}
	var chaEnv tallyImportEnvelope
	if err := xml.Unmarshal(chaXML, &chaEnv); err != nil {
		t.Fatalf("invalid XML for CHA: %v", err)
	}
	cv := chaEnv.Body.ImportData.RequestData.TallyMessage.Voucher
	if len(cv.LedgerEntries) != 2 {
		t.Fatalf("expected 2 ledger entries in CHA voucher, got %d", len(cv.LedgerEntries))
	}
	if cv.LedgerEntries[0].Amount != "-52978" || cv.LedgerEntries[0].IsPartyLedger != "No" || len(cv.LedgerEntries[0].BillAllocations) != 2 {
		t.Fatalf("unexpected CHA vendor ledger entry: %+v", cv.LedgerEntries[0])
	}
	if cv.LedgerEntries[0].BillAllocations[0].Amount != "-53891" || cv.LedgerEntries[0].BillAllocations[1].Amount != "913" {
		t.Fatalf("unexpected CHA vendor allocations: %+v", cv.LedgerEntries[0].BillAllocations)
	}
	if cv.LedgerEntries[1].Amount != "52978" || cv.LedgerEntries[1].IsPartyLedger != "Yes" || len(cv.LedgerEntries[1].BillAllocations) != 2 {
		t.Fatalf("unexpected CHA party ledger entry: %+v", cv.LedgerEntries[1])
	}

	// 3. XML Escaping on multi-bill allocation fields
	escIn := fixtures[1].input
	escIn.ProviderMapping.TallyLedgerName = `M & S <Logistics> "Air" 'Co'`
	escIn.Invoice.InvoiceNo = `INV&01/<A>`
	escIn.NarrationOverride = `Paid & accounted <tag> "ok" 'yes'`
	escIn.LedgerBillwise = map[string]bool{
		`M & S <Logistics> "Air" 'Co'`: true,
		"CGST Receivable":              true,
		"SGST Receivable":              true,
		"Clearing&Forwarding-Air":      false,
		"Warehouse Charges-Air":        true,
		"Transport Charges-Air":        true,
	}
	escPrev, err := BuildExpenseVoucherPreview(escIn)
	if err != nil {
		t.Fatalf("BuildExpenseVoucherPreview(esc) error: %v", err)
	}
	escXML, err := BuildCreateVoucherXML(`Comp & "Co"`, escPrev, false)
	if err != nil {
		t.Fatalf("BuildCreateVoucherXML(esc) error: %v", err)
	}
	var escEnv tallyImportEnvelope
	if err := xml.Unmarshal(escXML, &escEnv); err != nil {
		t.Fatalf("escaped multi-bill XML failed round-trip unmarshal: %v\n%s", err, string(escXML))
	}
	ev := escEnv.Body.ImportData.RequestData.TallyMessage.Voucher
	if ev.PartyLedgerName != escIn.ProviderMapping.TallyLedgerName {
		t.Fatalf("PARTYLEDGERNAME round-trip mismatch: got %q want %q", ev.PartyLedgerName, escIn.ProviderMapping.TallyLedgerName)
	}
	if ev.LedgerEntries[len(ev.LedgerEntries)-1].BillAllocations[0].Name != `INV&01/<A>/31.10.26` {
		t.Fatalf("BillAllocation Name round-trip mismatch: %+v", ev.LedgerEntries[len(ev.LedgerEntries)-1].BillAllocations[0])
	}

	// 4. Signed-sum mismatch error when BillAllocations signed sum != parent line signed amount
	badAllocSum := billPrev
	badAllocSum.Lines = append([]models.TallyVoucherLine(nil), billPrev.Lines...)
	badParty := badAllocSum.Lines[len(badAllocSum.Lines)-1]
	badParty.BillAllocations = append([]models.TallyVoucherBillAllocation(nil), badParty.BillAllocations...)
	badParty.BillAllocations[1].AmountINR += 1
	badAllocSum.Lines[len(badAllocSum.Lines)-1] = badParty
	if _, err := BuildCreateVoucherXML("Test Import Company", badAllocSum, false); err == nil {
		t.Fatalf("expected error when BillAllocations signed sum != parent line signed amount")
	}

	// Wrong Dr/Cr sign on allocation also fails signed-sum validation
	wrongSign := billPrev
	wrongSign.Lines = append([]models.TallyVoucherLine(nil), billPrev.Lines...)
	wrongParty := wrongSign.Lines[len(wrongSign.Lines)-1]
	wrongParty.BillAllocations = append([]models.TallyVoucherBillAllocation(nil), wrongParty.BillAllocations...)
	wrongParty.BillAllocations[1].DrCr = "Cr"
	wrongSign.Lines[len(wrongSign.Lines)-1] = wrongParty
	if _, err := BuildCreateVoucherXML("Test Import Company", wrongSign, false); err == nil {
		t.Fatalf("expected error when BillAllocations DrCr sign causes signed sum mismatch")
	}

	// 5. IsBillwiseOn == false omits BILLALLOCATIONS.LIST even if BillAllocations slice is non-empty
	noBillwise := billPrev
	noBillwise.Lines = append([]models.TallyVoucherLine(nil), billPrev.Lines...)
	noParty := noBillwise.Lines[len(noBillwise.Lines)-1]
	noParty.IsBillwiseOn = false
	noBillwise.Lines[len(noBillwise.Lines)-1] = noParty
	noBWXML, err := BuildCreateVoucherXML("Test Import Company", noBillwise, false)
	if err != nil {
		t.Fatalf("BuildCreateVoucherXML(noBillwise) error: %v", err)
	}
	var noBWEnv tallyImportEnvelope
	if err := xml.Unmarshal(noBWXML, &noBWEnv); err != nil {
		t.Fatalf("unmarshal noBillwise XML error: %v", err)
	}
	noBWParty := noBWEnv.Body.ImportData.RequestData.TallyMessage.Voucher.LedgerEntries[len(noBWEnv.Body.ImportData.RequestData.TallyMessage.Voucher.LedgerEntries)-1]
	if len(noBWParty.BillAllocations) != 0 {
		t.Fatalf("expected 0 BILLALLOCATIONS.LIST when IsBillwiseOn == false, got %+v", noBWParty.BillAllocations)
	}

	// 6. Invalid BillAllocation fields are rejected explicitly
	for _, mut := range []struct {
		name string
		fn   func(*models.TallyVoucherBillAllocation)
	}{
		{"emptyRefNo", func(a *models.TallyVoucherBillAllocation) { a.RefNo = "  " }},
		{"nonPositiveAmount", func(a *models.TallyVoucherBillAllocation) { a.AmountINR = 0 }},
		{"invalidDrCr", func(a *models.TallyVoucherBillAllocation) { a.DrCr = "XX" }},
	} {
		invalid := billPrev
		invalid.Lines = append([]models.TallyVoucherLine(nil), billPrev.Lines...)
		p := invalid.Lines[len(invalid.Lines)-1]
		p.BillAllocations = append([]models.TallyVoucherBillAllocation(nil), p.BillAllocations...)
		mut.fn(&p.BillAllocations[0])
		invalid.Lines[len(invalid.Lines)-1] = p
		if _, err := BuildCreateVoucherXML("Test Import Company", invalid, false); err == nil {
			t.Fatalf("expected error for invalid BillAllocation (%s)", mut.name)
		}
	}

	// 7. Existing INVOICE preview with empty ReferenceDateNormalized falls back to InvoiceDateNormalized
	invPrev, err := BuildVoucherPreview(baseMapperInput(EntryKindInvoice))
	if err != nil {
		t.Fatalf("BuildVoucherPreview(INVOICE) error: %v", err)
	}
	if invPrev.ReferenceDateNormalized != "" {
		t.Fatalf("expected empty ReferenceDateNormalized on INVOICE preview, got %q", invPrev.ReferenceDateNormalized)
	}
	invXML, err := BuildCreateVoucherXML("Test Import Company", invPrev, false)
	if err != nil {
		t.Fatalf("BuildCreateVoucherXML(INVOICE) error: %v", err)
	}
	var invEnv tallyImportEnvelope
	if err := xml.Unmarshal(invXML, &invEnv); err != nil {
		t.Fatalf("unmarshal INVOICE XML error: %v", err)
	}
	if invEnv.Body.ImportData.RequestData.TallyMessage.Voucher.ReferenceDate != "20261008" {
		t.Fatalf("expected INVOICE <REFERENCEDATE>20261008</REFERENCEDATE>, got %q", invEnv.Body.ImportData.RequestData.TallyMessage.Voucher.ReferenceDate)
	}
}

func TestBuildCreateVoucherXML_MatchesGoldenExpenseBaselines(t *testing.T) {
	for _, tc := range goldenExpenseInputs() {
		t.Run(tc.name, func(t *testing.T) {
			prev, err := BuildExpenseVoucherPreview(tc.input)
			if err != nil {
				t.Fatalf("BuildExpenseVoucherPreview failed: %v", err)
			}
			gotXML, err := BuildCreateVoucherXML("Test Import Company", prev, false)
			if err != nil {
				t.Fatalf("BuildCreateVoucherXML failed: %v", err)
			}

			goldenBytes, err := os.ReadFile(filepath.Join("testdata", tc.goldenFile))
			if err != nil {
				t.Fatalf("read %s: %v", tc.goldenFile, err)
			}

			gotTree := normalizeXMLTree(t, gotXML)
			wantTree := normalizeXMLTree(t, goldenBytes)
			if !reflect.DeepEqual(gotTree, wantTree) {
				t.Fatalf("generated XML does not match %s.\nGot:\n%s\nWant:\n%s", tc.goldenFile, string(gotXML), string(goldenBytes))
			}

			// Verify key structural invariants explicitly
			var env tallyImportEnvelope
			if err := xml.Unmarshal(gotXML, &env); err != nil {
				t.Fatalf("unmarshal generated XML: %v", err)
			}
			v := env.Body.ImportData.RequestData.TallyMessage.Voucher
			if v.VoucherNumber != "" || strings.Contains(string(gotXML), "<VOUCHERNUMBER>") {
				t.Fatalf("expected <VOUCHERNUMBER> omitted on Automatic numbering")
			}
			if v.Date == "" || v.Date != v.EffectiveDate || v.Date != v.ReferenceDate {
				t.Fatalf("expected DATE==EFFECTIVEDATE==REFERENCEDATE, got Date=%q Effective=%q Ref=%q", v.Date, v.EffectiveDate, v.ReferenceDate)
			}
			if v.PartyLedgerName == "" {
				t.Fatalf("expected non-empty PARTYLEDGERNAME")
			}
			partyCount := 0
			for _, le := range v.LedgerEntries {
				if le.IsPartyLedger == "Yes" {
					partyCount++
					if le.LedgerName != v.PartyLedgerName {
						t.Fatalf("party line %q != header PARTYLEDGERNAME %q", le.LedgerName, v.PartyLedgerName)
					}
				}
				if le.LedgerName == "Clearing&Forwarding-Air" || le.LedgerName == "TDS - Contract" {
					if len(le.BillAllocations) != 0 {
						t.Fatalf("expected BILLALLOCATIONS.LIST omitted on non-billwise ledger %q, got %+v", le.LedgerName, le.BillAllocations)
					}
				}
			}
			if partyCount != 1 {
				t.Fatalf("expected exactly 1 ISPARTYLEDGER=Yes line, got %d", partyCount)
			}
		})
	}
}

func TestFetchJournalVouchersInFY_ParsesNestedAllocations(t *testing.T) {
	var capturedBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		capturedBody = string(bodyBytes)
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<ENVELOPE><HEADER><STATUS>1</STATUS></HEADER><BODY><DATA><COLLECTION>
			<VOUCHER REMOTEID="MANUAL-253">
				<MASTERID>1253</MASTERID>
				<VOUCHERNUMBER>253</VOUCHERNUMBER>
				<VOUCHERTYPENAME>Expenses Journal</VOUCHERTYPENAME>
				<DATE>20261118</DATE>
				<REFERENCE>DEVP/INZI260827-01/27.08.26</REFERENCE>
				<PARTYLEDGERNAME>YASUDA LOGISTICS&#4;</PARTYLEDGERNAME>
				<REMOTEID>MANUAL-253</REMOTEID>
				<AMOUNT>22075.00</AMOUNT>
				<ALLLEDGERENTRIES.LIST>
					<LEDGERNAME>LCL Charges</LEDGERNAME>
					<AMOUNT>-19030.00</AMOUNT>
					<BILLALLOCATIONS.LIST>
						<NAME>DEVP/INZI260827-01/27.08.26</NAME>
						<BILLTYPE>New Ref</BILLTYPE>
						<AMOUNT>-16530.00</AMOUNT>
					</BILLALLOCATIONS.LIST>
					<BILLALLOCATIONS.LIST>
						<NAME>DEVP/INZI260827-01/27.08.26</NAME>
						<BILLTYPE>New Ref</BILLTYPE>
						<AMOUNT>-2500.00</AMOUNT>
					</BILLALLOCATIONS.LIST>
				</ALLLEDGERENTRIES.LIST>
				<ALLLEDGERENTRIES.LIST>
					<LEDGERNAME>TDS - Contract</LEDGERNAME>
					<AMOUNT>381.00</AMOUNT>
				</ALLLEDGERENTRIES.LIST>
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
						<NAME>TLLIS102603590/11.11.26</NAME>
						<BILLTYPE>New Ref</BILLTYPE>
						<AMOUNT>2950.00</AMOUNT>
					</BILLALLOCATIONS.LIST>
				</ALLLEDGERENTRIES.LIST>
			</VOUCHER>
			<VOUCHER>
				<MASTERID>1432</MASTERID>
				<VOUCHERNUMBER>432</VOUCHERNUMBER>
				<VOUCHERTYPENAME>Journal</VOUCHERTYPENAME>
				<DATE>20261125</DATE>
				<REFERENCE>I24SL1126/071705/19.11.26/TDS</REFERENCE>
				<PARTYLEDGERNAME>MANTHRA SHIPPING</PARTYLEDGERNAME>
				<REMOTEID>IMPMGR-EXP-COMP-1-INV-431-CHA</REMOTEID>
				<AMOUNT>52978.00</AMOUNT>
				<ALLLEDGERENTRIES.LIST>
					<LEDGERNAME>Ennore Cargo</LEDGERNAME>
					<AMOUNT>-52978.00</AMOUNT>
					<BILLALLOCATIONS.LIST>
						<NAME>I24SL1126/071705/19.11.26</NAME>
						<BILLTYPE>Agst Ref</BILLTYPE>
						<AMOUNT>-53891.00</AMOUNT>
					</BILLALLOCATIONS.LIST>
					<BILLALLOCATIONS.LIST>
						<NAME>I24SL1126/071705/19.11.26/TDS</NAME>
						<BILLTYPE>Agst Ref</BILLTYPE>
						<AMOUNT>913.00</AMOUNT>
					</BILLALLOCATIONS.LIST>
				</ALLLEDGERENTRIES.LIST>
				<ALLLEDGERENTRIES.LIST>
					<LEDGERNAME>MANTHRA SHIPPING</LEDGERNAME>
					<AMOUNT>52978.00</AMOUNT>
					<BILLALLOCATIONS.LIST>
						<NAME>482A/23.11.26</NAME>
						<BILLTYPE>New Ref</BILLTYPE>
						<AMOUNT>53891.00</AMOUNT>
					</BILLALLOCATIONS.LIST>
					<BILLALLOCATIONS.LIST>
						<NAME>482A/23.11.26/TDS</NAME>
						<BILLTYPE>New Ref</BILLTYPE>
						<AMOUNT>-913.00</AMOUNT>
					</BILLALLOCATIONS.LIST>
				</ALLLEDGERENTRIES.LIST>
			</VOUCHER>
		</COLLECTION></DATA></BODY></ENVELOPE>`))
	}))
	defer srv.Close()

	client, err := NewTallyClient(srv.URL, 2*time.Second, 2*time.Second)
	if err != nil {
		t.Fatalf("NewTallyClient failed: %v", err)
	}

	ctx := context.Background()
	if _, err := client.FetchJournalVouchersInFY(ctx, "Test Import Company", "2026-04-01", "2027-03-31", nil); err == nil {
		t.Fatalf("expected error when voucherTypes slice is empty")
	}

	records, err := client.FetchJournalVouchersInFY(
		ctx,
		"Test Import Company",
		"2026-04-01",
		"2027-03-31",
		[]string{"Expenses Journal", "Journal", "Expenses Journal"},
	)
	if err != nil {
		t.Fatalf("FetchJournalVouchersInFY failed: %v", err)
	}

	// Verify TDL query filtering & requested fields
	if strings.Contains(capturedBody, "Day Book") || strings.Contains(capturedBody, "DayBook") {
		t.Fatalf("TDL query must never export Day Book:\n%s", capturedBody)
	}
	var reqEnv tdlExportEnvelope
	if err := xml.Unmarshal([]byte(capturedBody), &reqEnv); err != nil {
		t.Fatalf("unmarshal outgoing TDL request: %v\n%s", err, capturedBody)
	}
	sv := reqEnv.Body.Desc.StaticVariables
	if sv.SVCurrentCompany != "Test Import Company" || sv.SVFromDate != "20260401" || sv.SVToDate != "20270331" {
		t.Fatalf("unexpected TDL static variables: %+v", sv)
	}
	col := reqEnv.Body.Desc.TDL.TDLMessage.Collection
	sys := reqEnv.Body.Desc.TDL.TDLMessage.System
	if col.Filter != "ImpMgrJournalVoucherFilter" || sys == nil {
		t.Fatalf("expected ImpMgrJournalVoucherFilter on collection: col=%+v sys=%+v", col, sys)
	}
	if !strings.Contains(sys.Formula, `$VoucherTypeName = "Expenses Journal"`) ||
		!strings.Contains(sys.Formula, `$VoucherTypeName = "Journal"`) ||
		strings.Count(sys.Formula, "Expenses Journal") != 1 {
		t.Fatalf("unexpected deduplicated TDL filter formula: %q", sys.Formula)
	}
	for _, requiredField := range []string{
		"MasterId",
		"VoucherNumber",
		"VoucherTypeName",
		"Date",
		"Reference",
		"PartyLedgerName",
		"RemoteId",
		"Amount",
		"AllLedgerEntries.LedgerName",
		"AllLedgerEntries.Amount",
		"AllLedgerEntries.BillAllocations.Name",
		"AllLedgerEntries.BillAllocations.BillType",
		"AllLedgerEntries.BillAllocations.Amount",
	} {
		if !strings.Contains(col.Fetch, requiredField) {
			t.Fatalf("expected TDL FETCH to contain %q, got %q", requiredField, col.Fetch)
		}
	}

	if len(records) != 2 {
		t.Fatalf("expected 2 journal voucher records, got %d", len(records))
	}

	v253 := records[0]
	if v253.MasterID != "1253" || v253.VoucherNumber != "253" || v253.VoucherType != "Expenses Journal" ||
		v253.Date != "2026-11-18" || v253.PartyLedgerName != "YASUDA LOGISTICS" || v253.AmountINR != 22075 {
		t.Fatalf("unexpected Vch 253 header: %+v", v253)
	}
	if len(v253.LedgerEntries) != 3 {
		t.Fatalf("expected 3 ledger entries in Vch 253, got %d: %+v", len(v253.LedgerEntries), v253.LedgerEntries)
	}
	yasuda := v253.LedgerEntries[2]
	if yasuda.LedgerName != "YASUDA LOGISTICS" || yasuda.IsDebit || yasuda.AmountINR != 22075 || len(yasuda.BillAllocations) != 3 {
		t.Fatalf("unexpected YASUDA ledger entry: %+v", yasuda)
	}
	if yasuda.BillAllocations[0].Name != "YLLIS102602591/16.09.26" || yasuda.BillAllocations[0].IsDebit || yasuda.BillAllocations[0].AmountINR != 19506 {
		t.Fatalf("unexpected YLLIS alloc: %+v", yasuda.BillAllocations[0])
	}
	if yasuda.BillAllocations[1].Name != "YLLIS102602591/16.09.26/tds" || !yasuda.BillAllocations[1].IsDebit || yasuda.BillAllocations[1].AmountINR != 381 {
		t.Fatalf("unexpected mixed-case /tds alloc: %+v", yasuda.BillAllocations[1])
	}
	if yasuda.BillAllocations[2].Name != "TLLIS102603590/11.11.26" || yasuda.BillAllocations[2].IsDebit || yasuda.BillAllocations[2].AmountINR != 2950 {
		t.Fatalf("unexpected TLLIS clubbed alloc: %+v", yasuda.BillAllocations[2])
	}

	v432 := records[1]
	if v432.MasterID != "1432" || v432.VoucherType != "Journal" || v432.RemoteID != "IMPMGR-EXP-COMP-1-INV-431-CHA" {
		t.Fatalf("unexpected Vch 432 header: %+v", v432)
	}
	ennore := v432.LedgerEntries[0]
	if ennore.LedgerName != "Ennore Cargo" || !ennore.IsDebit || ennore.AmountINR != 52978 || len(ennore.BillAllocations) != 2 {
		t.Fatalf("unexpected Ennore Cargo entry in Vch 432: %+v", ennore)
	}
	if ennore.BillAllocations[0].BillType != "Agst Ref" || !ennore.BillAllocations[0].IsDebit || ennore.BillAllocations[0].AmountINR != 53891 {
		t.Fatalf("unexpected Ennore gross Agst Ref: %+v", ennore.BillAllocations[0])
	}
	if ennore.BillAllocations[1].BillType != "Agst Ref" || ennore.BillAllocations[1].IsDebit || ennore.BillAllocations[1].AmountINR != 913 {
		t.Fatalf("unexpected Ennore TDS Agst Ref: %+v", ennore.BillAllocations[1])
	}

	if _, err := client.FetchJournalVouchersInFY(ctx, "Test Import Company", "not-a-date", "2027-03-31", []string{"Expenses Journal"}); err == nil {
		t.Fatalf("expected error for invalid fyStart date")
	}
	if _, err := client.FetchJournalVouchersInFY(ctx, "Test Import Company", "2026-04-01", "not-a-date", []string{"Expenses Journal"}); err == nil {
		t.Fatalf("expected error for invalid fyEnd date")
	}

	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<ENVELOPE><HEADER><STATUS>0</STATUS></HEADER><BODY><DATA><LINEERROR>Company not loaded</LINEERROR></DATA></BODY></ENVELOPE>`))
	}))
	defer errSrv.Close()
	errClient, err := NewTallyClient(errSrv.URL, 2*time.Second, 2*time.Second)
	if err != nil {
		t.Fatalf("NewTallyClient(errSrv) failed: %v", err)
	}
	if _, err := errClient.FetchJournalVouchersInFY(ctx, "Missing Co", "2026-04-01", "2027-03-31", []string{"Expenses Journal"}); err == nil || !strings.Contains(err.Error(), "Company not loaded") {
		t.Fatalf("expected LINEERROR error from FetchJournalVouchersInFY, got: %v", err)
	}
}

func TestFetchPendingBills_PreservesSignedDrAndCrBalance(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<ENVELOPE><HEADER><STATUS>1</STATUS></HEADER><BODY><DATA><COLLECTION>
			<BILL NAME="377A/14.10.26">
				<NAME>377A/14.10.26</NAME>
				<PARENT>MANTHRA SHIPPING</PARENT>
				<BILLDATE>20261014</BILLDATE>
				<CLOSINGBALANCE>51684.00</CLOSINGBALANCE>
			</BILL>
			<BILL NAME="448A/07.11.26">
				<NAME>448A/07.11.26</NAME>
				<PARENT>MANTHRA SHIPPING</PARENT>
				<BILLDATE>20261107</BILLDATE>
				<CLOSINGBALANCE>72,039.00 Cr</CLOSINGBALANCE>
			</BILL>
			<BILL NAME="377A/14.10.26/TDS">
				<NAME>377A/14.10.26/TDS</NAME>
				<PARENT>MANTHRA SHIPPING</PARENT>
				<BILLDATE>20261014</BILLDATE>
				<CLOSINGBALANCE>-876.00</CLOSINGBALANCE>
			</BILL>
			<BILL NAME="MAASI26-27-09019/14.10.26">
				<NAME>MAASI26-27-09019/14.10.26</NAME>
				<PARENT>MANTHRA SHIPPING</PARENT>
				<BILLDATE>20261014</BILLDATE>
				<CLOSINGBALANCE>32,340.00 Dr</CLOSINGBALANCE>
			</BILL>
			<BILL NAME="ADV-500">
				<NAME>ADV-500</NAME>
				<PARENT>MANTHRA SHIPPING</PARENT>
				<BILLDATE>20261020</BILLDATE>
				<CLOSINGBALANCE>(-)500.00</CLOSINGBALANCE>
			</BILL>
		</COLLECTION></DATA></BODY></ENVELOPE>`))
	}))
	defer srv.Close()

	client, err := NewTallyClient(srv.URL, 2*time.Second, 2*time.Second)
	if err != nil {
		t.Fatalf("NewTallyClient failed: %v", err)
	}

	bills, err := client.FetchPendingBills(context.Background(), "Test Import Company", "MANTHRA SHIPPING")
	if err != nil {
		t.Fatalf("FetchPendingBills failed: %v", err)
	}
	if len(bills) != 5 {
		t.Fatalf("expected 5 pending bills, got %d", len(bills))
	}

	want := []struct {
		name    string
		rupees  int64
		isDebit bool
	}{
		{"377A/14.10.26", 51684, false},
		{"448A/07.11.26", 72039, false},
		{"377A/14.10.26/TDS", 876, true},
		{"MAASI26-27-09019/14.10.26", 32340, true},
		{"ADV-500", 500, true},
	}

	for i, w := range want {
		got := bills[i]
		if got.Name != w.name || got.PendingRupees != w.rupees || got.IsDebit != w.isDebit {
			t.Fatalf("bill[%d] = %+v, want {Name:%q PendingRupees:%d IsDebit:%v}", i, got, w.name, w.rupees, w.isDebit)
		}
	}
}
