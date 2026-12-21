package tally

import (
	"strings"
	"testing"

	"github.com/janayuv/import-manager-next/backend/models"
)

func defaultExpenseSettings() models.TallySettings {
	return models.TallySettings{
		ID:                        1,
		ExpenseVoucherType:        "Expenses Journal",
		ExpenseCGSTLedger:         "CGST Receivable",
		ExpenseSGSTLedger:         "SGST Receivable",
		ExpenseIGSTLedger:         "IGST Receivable",
		ExpenseTDSLedger:          "TDS - Contract",
		ExpenseRoundOffLedger:     "Round Off",
		ExpenseDefaultVoucherDate: DefaultVoucherDateToday,
		ExpenseLineRefSource:      RefSourceAuto,
		ExpenseNarrationTemplate:  DefaultExpenseNarrationTemplate,
	}
}

func makeExpenseLine(id, typeID, typeName string, amtPaise, cgstPaise, sgstPaise, igstPaise, tdsPaise int64, tdsRateBP int64, manualGST bool) models.ExpenseLine {
	return models.ExpenseLine{
		ID:              id,
		ExpenseTypeID:   typeID,
		ExpenseTypeName: typeName,
		AmountPaise:     amtPaise,
		IsManualGST:     manualGST,
		CGSTRateBP:      900,
		SGSTRateBP:      900,
		IGSTRateBP:      0,
		TDSRateBP:       tdsRateBP,
		CGSTPaise:       cgstPaise,
		SGSTPaise:       sgstPaise,
		IGSTPaise:       igstPaise,
		TDSPaise:        tdsPaise,
		TotalPaise:      amtPaise + cgstPaise + sgstPaise + igstPaise,
		NetPaise:        amtPaise + cgstPaise + sgstPaise + igstPaise - tdsPaise,
	}
}

func findLineByLedger(lines []models.TallyVoucherLine, ledger string) *models.TallyVoucherLine {
	for i := range lines {
		if strings.EqualFold(lines[i].Ledger, ledger) {
			return &lines[i]
		}
	}
	return nil
}

func assertBalancedPreview(t *testing.T, prev models.TallyVoucherPreview) {
	t.Helper()
	var dr, cr int64
	for _, ln := range prev.Lines {
		if ln.OmittedInXML {
			continue
		}
		if ln.AmountINR <= 0 {
			t.Fatalf("line %q has non-positive AmountINR=%d", ln.Ledger, ln.AmountINR)
		}
		switch ln.DrCr {
		case "Dr":
			dr += ln.AmountINR
		case "Cr":
			cr += ln.AmountINR
		default:
			t.Fatalf("line %q has invalid DrCr=%q", ln.Ledger, ln.DrCr)
		}
		if ln.IsBillwiseOn && len(ln.BillAllocations) > 0 {
			var signedAlloc int64
			for _, alloc := range ln.BillAllocations {
				if alloc.DrCr == "Dr" {
					signedAlloc -= alloc.AmountINR
				} else {
					signedAlloc += alloc.AmountINR
				}
			}
			expectedSigned := ln.AmountINR
			if ln.DrCr == "Dr" {
				expectedSigned = -ln.AmountINR
			}
			if signedAlloc != expectedSigned {
				t.Fatalf("line %q BillAllocations signed sum %d != parent signed %d", ln.Ledger, signedAlloc, expectedSigned)
			}
		}
	}
	if dr <= 0 || dr != cr {
		t.Fatalf("unbalanced voucher: Dr=%d Cr=%d", dr, cr)
	}
	if prev.TotalDrINR != dr || prev.TotalCrINR != cr {
		t.Fatalf("preview totals mismatch: TotalDrINR=%d (actual %d), TotalCrINR=%d (actual %d)", prev.TotalDrINR, dr, prev.TotalCrINR, cr)
	}
}

func TestBuildExpenseVoucher_Fixtures(t *testing.T) {
	manthraMapping := models.TallyServiceProviderMapping{
		ServiceProviderID: "SP-MANTHRA",
		TallyLedgerName:   "MANTHRA SHIPPING",
		LineRefSource:     RefSourceInherit,
	}

	type expectedBillLine struct {
		ledger       string
		drCr         string
		amountINR    int64
		isBillwise   bool
		allocRefNo   string
		allocRefType string
	}

	tests := []struct {
		name              string
		input             ExpenseMapperInput
		wantPrimaryRef    string
		wantRefDate       string
		wantRemoteID      string
		wantGrossINR      int64
		wantNetPartyINR   int64
		wantPartyRefType  string
		wantPartyPurpose  string
		wantLines         []expectedBillLine
		wantDriftWarning  bool
		checkCHA          bool
		wantCHAPrimaryRef string
		wantCHARefType    string
		wantCHAPurpose    string
		wantCHARefNo      string
		chaPendingBills   []TallyPendingBill
	}{
		{
			name: "1_Vch630_CUGlobal_Direct_IGST",
			input: ExpenseMapperInput{
				CompanyID: "COMP-1",
				EntryKind: EntryKindExpenseBill,
				Today:     "2026-09-30",
				Invoice: models.ExpenseInvoice{
					ID:                "INV-630",
					ShipmentID:        "SH-630",
					ServiceProviderID: "SP-CU",
					InvoiceNo:         "2026-27/TI00671",
					InvoiceDate:       "2026-09-29",
					Currency:          "INR",
					TotalAmountPaise:  3434980,
					NetAmountPaise:    3376760,
					Lines: []models.ExpenseLine{
						makeExpenseLine("L1", "ET-CONT", "Container Charges", 2911000, 0, 0, 523980, 58220, 200, false),
					},
				},
				Shipment: models.Shipment{
					ID:            "SH-630",
					InvoiceNumber: "ICKK-CHEN260827",
					InvoiceDate:   "2026-08-27",
					ShipmentMode:  "FCL",
				},
				Supplier: models.Supplier{ShortName: "INZI KOREA"},
				Settings: defaultExpenseSettings(),
				ProviderMapping: models.TallyServiceProviderMapping{
					ServiceProviderID: "SP-CU",
					TallyLedgerName:   "CU Global Logistics",
				},
				ExpenseTypeMappings: []models.TallyExpenseTypeMapping{
					{ExpenseTypeID: "ET-CONT", ShipmentMode: "", TallyExpenseLedger: "Container Charges"},
				},
				PartyBillsLoaded: true,
			},
			wantPrimaryRef:   "ICKK-CHEN260827/27.08.26",
			wantRefDate:      "2026-09-30",
			wantRemoteID:     "IMPMGR-EXP-COMP-1-INV-630-BILL",
			wantGrossINR:     34350,
			wantNetPartyINR:  33768,
			wantPartyRefType: "New Ref",
			wantPartyPurpose: ExpensePurposeNew,
			wantLines: []expectedBillLine{
				{ledger: "Container Charges", drCr: "Dr", amountINR: 29110, isBillwise: true, allocRefNo: "ICKK-CHEN260827/27.08.26", allocRefType: "New Ref"},
				{ledger: "IGST Receivable", drCr: "Dr", amountINR: 5240, isBillwise: true, allocRefNo: "2026-27/TI00671/29.09.26", allocRefType: "New Ref"},
				{ledger: "TDS - Contract", drCr: "Cr", amountINR: 582, isBillwise: false},
				{ledger: "CU Global Logistics", drCr: "Cr", amountINR: 33768, isBillwise: true},
			},
		},
		{
			name: "2_Vch36_CUGlobal_Direct_IGST_Rounding",
			input: ExpenseMapperInput{
				CompanyID: "COMP-1",
				EntryKind: EntryKindExpenseBill,
				Today:     "2026-11-02",
				Invoice: models.ExpenseInvoice{
					ID:                "INV-36",
					ShipmentID:        "SH-36",
					ServiceProviderID: "SP-CU",
					InvoiceNo:         "2026-27/TI00735",
					InvoiceDate:       "2026-10-28",
					Currency:          "INR",
					TotalAmountPaise:  6415660,
					NetAmountPaise:    6306920,
					Lines: []models.ExpenseLine{
						makeExpenseLine("L1", "ET-CONT", "Container Charges", 5437000, 0, 0, 978660, 108740, 200, false),
					},
				},
				Shipment: models.Shipment{
					ID:            "SH-36",
					InvoiceNumber: "ICKO-CHEN260911",
					InvoiceDate:   "2026-09-11",
					ShipmentMode:  "Sea",
				},
				Supplier: models.Supplier{ShortName: "INZI KOREA"},
				Settings: defaultExpenseSettings(),
				ProviderMapping: models.TallyServiceProviderMapping{
					ServiceProviderID: "SP-CU",
					TallyLedgerName:   "CU Global Logistics",
				},
				ExpenseTypeMappings: []models.TallyExpenseTypeMapping{
					{ExpenseTypeID: "ET-CONT", ShipmentMode: "", TallyExpenseLedger: "Container Charges"},
				},
				PartyBillsLoaded: true,
			},
			wantPrimaryRef:   "ICKO-CHEN260911/11.09.26",
			wantRefDate:      "2026-11-02",
			wantRemoteID:     "IMPMGR-EXP-COMP-1-INV-36-BILL",
			wantGrossINR:     64157,
			wantNetPartyINR:  63070,
			wantPartyRefType: "New Ref",
			wantPartyPurpose: ExpensePurposeNew,
			wantLines: []expectedBillLine{
				{ledger: "Container Charges", drCr: "Dr", amountINR: 54370, isBillwise: true, allocRefNo: "ICKO-CHEN260911/11.09.26", allocRefType: "New Ref"},
				{ledger: "IGST Receivable", drCr: "Dr", amountINR: 9787, isBillwise: true, allocRefNo: "2026-27/TI00735/28.10.26", allocRefType: "New Ref"},
				{ledger: "TDS - Contract", drCr: "Cr", amountINR: 1087, isBillwise: false},
				{ledger: "CU Global Logistics", drCr: "Cr", amountINR: 63070, isBillwise: true},
			},
		},
		{
			name: "3_Vch623_Manthra_Air_MixedBillwise_MergedGST",
			input: ExpenseMapperInput{
				CompanyID: "COMP-1",
				EntryKind: EntryKindExpenseBill,
				Today:     "2026-10-31",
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
			wantPrimaryRef:   "436/31.10.26",
			wantRefDate:      "2026-10-31",
			wantRemoteID:     "IMPMGR-EXP-COMP-1-INV-623-BILL",
			wantGrossINR:     6030,
			wantNetPartyINR:  5928,
			wantPartyRefType: "New Ref",
			wantPartyPurpose: ExpensePurposeNew,
			wantLines: []expectedBillLine{
				{ledger: "Clearing&Forwarding-Air", drCr: "Dr", amountINR: 2150, isBillwise: false},
				{ledger: "Warehouse Charges-Air", drCr: "Dr", amountINR: 460, isBillwise: true, allocRefNo: "436/31.10.26", allocRefType: "New Ref"},
				{ledger: "Transport Charges-Air", drCr: "Dr", amountINR: 2500, isBillwise: true, allocRefNo: "436/31.10.26", allocRefType: "New Ref"},
				{ledger: "CGST Receivable", drCr: "Dr", amountINR: 460, isBillwise: true, allocRefNo: "436/31.10.26", allocRefType: "New Ref"},
				{ledger: "SGST Receivable", drCr: "Dr", amountINR: 460, isBillwise: true, allocRefNo: "436/31.10.26", allocRefType: "New Ref"},
				{ledger: "TDS - Contract", drCr: "Cr", amountINR: 102, isBillwise: false},
				{ledger: "MANTHRA SHIPPING", drCr: "Cr", amountINR: 5928, isBillwise: true},
			},
		},
		{
			name: "4_Vch90_Freightbridge_LCL",
			input: ExpenseMapperInput{
				CompanyID: "COMP-1",
				EntryKind: EntryKindExpenseBill,
				Today:     "2026-10-06",
				Invoice: models.ExpenseInvoice{
					ID:                "INV-90",
					ShipmentID:        "SH-90",
					ServiceProviderID: "SP-FB",
					InvoiceNo:         "C/IL/0926/00960",
					InvoiceDate:       "2026-09-21",
					Currency:          "INR",
					TotalAmountPaise:  3283822,
					NetAmountPaise:    3228164,
					Lines: []models.ExpenseLine{
						makeExpenseLine("L1", "ET-LCL", "LCL Charges", 2782900, 250461, 250461, 0, 55658, 200, false),
					},
				},
				Shipment: models.Shipment{
					ID:            "SH-90",
					InvoiceNumber: "NBHS2026081409",
					InvoiceDate:   "2026-08-14",
					ShipmentMode:  "LCL",
				},
				Supplier: models.Supplier{ShortName: "NINGBO"},
				Settings: defaultExpenseSettings(),
				ProviderMapping: models.TallyServiceProviderMapping{
					ServiceProviderID: "SP-FB",
					TallyLedgerName:   "FREIGHTBRIDGE",
				},
				ExpenseTypeMappings: []models.TallyExpenseTypeMapping{
					{ExpenseTypeID: "ET-LCL", ShipmentMode: "", TallyExpenseLedger: "LCL Charges"},
				},
				PartyBillsLoaded: true,
			},
			wantPrimaryRef:   "NBHS2026081409/14.08.26",
			wantRefDate:      "2026-10-06",
			wantRemoteID:     "IMPMGR-EXP-COMP-1-INV-90-BILL",
			wantGrossINR:     32839,
			wantNetPartyINR:  32282,
			wantPartyRefType: "New Ref",
			wantPartyPurpose: ExpensePurposeNew,
			wantDriftWarning: true, // 32839 vs RoundNearestRupee(3283822)/100 = 32838
			wantLines: []expectedBillLine{
				{ledger: "LCL Charges", drCr: "Dr", amountINR: 27829, isBillwise: true, allocRefNo: "NBHS2026081409/14.08.26", allocRefType: "New Ref"},
				{ledger: "CGST Receivable", drCr: "Dr", amountINR: 2505, isBillwise: true, allocRefNo: "C/IL/0926/00960/21.09.26", allocRefType: "New Ref"},
				{ledger: "SGST Receivable", drCr: "Dr", amountINR: 2505, isBillwise: true, allocRefNo: "C/IL/0926/00960/21.09.26", allocRefType: "New Ref"},
				{ledger: "TDS - Contract", drCr: "Cr", amountINR: 557, isBillwise: false},
				{ledger: "FREIGHTBRIDGE", drCr: "Cr", amountINR: 32282, isBillwise: true},
			},
		},
		{
			name: "5_Vch80_81_Ennore_CHA_StoredGST_NonRecomputation",
			input: ExpenseMapperInput{
				CompanyID: "COMP-1",
				EntryKind: EntryKindExpenseBill,
				Today:     "2026-11-09",
				Invoice: models.ExpenseInvoice{
					ID:                      "INV-80",
					ShipmentID:              "SH-80",
					ServiceProviderID:       "SP-ENNORE",
					InvoiceNo:               "I24SL1126/069065",
					InvoiceDate:             "2026-11-06",
					Currency:                "INR",
					IsPaidByClearingAgent:   true,
					ClearingAgentID:         "SP-MANTHRA",
					CHAReimburseInvoiceNo:   "448A",
					CHAReimburseInvoiceDate: "2026-11-07",
					TotalAmountPaise:        7203900,
					NetAmountPaise:          7081802,
					Lines: []models.ExpenseLine{
						// 9% of 61,049 = 5,494.41, but vendor invoice stored 5,495.00; mapper MUST keep 5,495!
						makeExpenseLine("L1", "ET-WH", "Warehouse", 6104900, 549500, 549500, 0, 122098, 200, true),
					},
				},
				Shipment: models.Shipment{
					ID:            "SH-80",
					InvoiceNumber: "ICK-ICI260915SEA",
					InvoiceDate:   "2026-09-15",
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
			wantPrimaryRef:   "ICK-ICI260915SEA/15.09.26",
			wantRefDate:      "2026-11-09",
			wantRemoteID:     "IMPMGR-EXP-COMP-1-INV-80-BILL",
			wantGrossINR:     72039,
			wantNetPartyINR:  70818,
			wantPartyRefType: "New Ref",
			wantPartyPurpose: ExpensePurposeNew,
			wantLines: []expectedBillLine{
				{ledger: "Warehouse Charges-LCL", drCr: "Dr", amountINR: 61049, isBillwise: true, allocRefNo: "ICK-ICI260915SEA/15.09.26", allocRefType: "New Ref"},
				{ledger: "CGST Receivable", drCr: "Dr", amountINR: 5495, isBillwise: true, allocRefNo: "I24SL1126/069065/06.11.26", allocRefType: "New Ref"},
				{ledger: "SGST Receivable", drCr: "Dr", amountINR: 5495, isBillwise: true, allocRefNo: "I24SL1126/069065/06.11.26", allocRefType: "New Ref"},
				{ledger: "TDS - Contract", drCr: "Cr", amountINR: 1221, isBillwise: false},
				{ledger: "Ennore Cargo", drCr: "Cr", amountINR: 70818, isBillwise: true},
			},
			checkCHA:          true,
			wantCHAPrimaryRef: "I24SL1126/069065/06.11.26/TDS",
			wantCHARefType:    "New Ref",
			wantCHAPurpose:    ExpensePurposeNew,
			wantCHARefNo:      "448A/07.11.26",
		},
		{
			name: "6_Vch431_432_Ennore_CHA_NewRef",
			input: ExpenseMapperInput{
				CompanyID: "COMP-1",
				EntryKind: EntryKindExpenseBill,
				Today:     "2026-11-25",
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
			wantPrimaryRef:   "ICKK-CHEN261014/14.10.26",
			wantRefDate:      "2026-11-25",
			wantRemoteID:     "IMPMGR-EXP-COMP-1-INV-431-BILL",
			wantGrossINR:     53891,
			wantNetPartyINR:  52978,
			wantPartyRefType: "New Ref",
			wantPartyPurpose: ExpensePurposeNew,
			wantDriftWarning: true, // 53891 vs RoundNearestRupee(5389178)/100 = 53892
			wantLines: []expectedBillLine{
				{ledger: "Warehouse Charges-LCL", drCr: "Dr", amountINR: 45671, isBillwise: true, allocRefNo: "ICKK-CHEN261014/14.10.26", allocRefType: "New Ref"},
				{ledger: "CGST Receivable", drCr: "Dr", amountINR: 4110, isBillwise: true, allocRefNo: "I24SL1126/071705/19.11.26", allocRefType: "New Ref"},
				{ledger: "SGST Receivable", drCr: "Dr", amountINR: 4110, isBillwise: true, allocRefNo: "I24SL1126/071705/19.11.26", allocRefType: "New Ref"},
				{ledger: "TDS - Contract", drCr: "Cr", amountINR: 913, isBillwise: false},
				{ledger: "Ennore Cargo", drCr: "Cr", amountINR: 52978, isBillwise: true},
			},
			checkCHA:          true,
			wantCHAPrimaryRef: "I24SL1126/071705/19.11.26/TDS",
			wantCHARefType:    "New Ref",
			wantCHAPurpose:    ExpensePurposeNew,
			wantCHARefNo:      "482A/23.11.26",
		},
		{
			name: "7_Vch230_231_Kailash_CHA_377A_First_NewRef",
			input: ExpenseMapperInput{
				CompanyID: "COMP-1",
				EntryKind: EntryKindExpenseBill,
				Today:     "2026-10-16",
				Invoice: models.ExpenseInvoice{
					ID:                      "INV-230",
					ShipmentID:              "SH-230",
					ServiceProviderID:       "SP-KAILASH",
					InvoiceNo:               "KINVLCL262715765",
					InvoiceDate:             "2026-10-09",
					Currency:                "INR",
					IsPaidByClearingAgent:   true,
					ClearingAgentID:         "SP-MANTHRA",
					CHAReimburseInvoiceNo:   "377A",
					CHAReimburseInvoiceDate: "2026-10-14",
					TotalAmountPaise:        5168400,
					NetAmountPaise:          5080800,
					Lines: []models.ExpenseLine{
						makeExpenseLine("L1", "ET-WH", "Warehouse", 4380000, 394200, 394200, 0, 87600, 200, false),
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
					ServiceProviderID: "SP-KAILASH",
					TallyLedgerName:   "Kailash CFS",
				},
				ClearingAgentMapping: manthraMapping,
				ExpenseTypeMappings: []models.TallyExpenseTypeMapping{
					{ExpenseTypeID: "ET-WH", ShipmentMode: "LCL", TallyExpenseLedger: "Warehouse Charges-LCL"},
				},
				PartyBillsLoaded: true,
				CHABillsLoaded:   true,
			},
			wantPrimaryRef:   "DEVP/INZI260730-01/30.07.26",
			wantRefDate:      "2026-10-16",
			wantRemoteID:     "IMPMGR-EXP-COMP-1-INV-230-BILL",
			wantGrossINR:     51684,
			wantNetPartyINR:  50808,
			wantPartyRefType: "New Ref",
			wantPartyPurpose: ExpensePurposeNew,
			wantLines: []expectedBillLine{
				{ledger: "Warehouse Charges-LCL", drCr: "Dr", amountINR: 43800, isBillwise: true, allocRefNo: "DEVP/INZI260730-01/30.07.26", allocRefType: "New Ref"},
				{ledger: "CGST Receivable", drCr: "Dr", amountINR: 3942, isBillwise: true, allocRefNo: "KINVLCL262715765/09.10.26", allocRefType: "New Ref"},
				{ledger: "SGST Receivable", drCr: "Dr", amountINR: 3942, isBillwise: true, allocRefNo: "KINVLCL262715765/09.10.26", allocRefType: "New Ref"},
				{ledger: "TDS - Contract", drCr: "Cr", amountINR: 876, isBillwise: false},
				{ledger: "Kailash CFS", drCr: "Cr", amountINR: 50808, isBillwise: true},
			},
			checkCHA:          true,
			wantCHAPrimaryRef: "KINVLCL262715765/09.10.26/TDS",
			wantCHARefType:    "New Ref",
			wantCHAPurpose:    ExpensePurposeNew,
			wantCHARefNo:      "377A/14.10.26",
		},
		{
			name: "8_Vch232_233_TotalTransport_CHA_377A_Second_AgstRef_ADD",
			input: ExpenseMapperInput{
				CompanyID: "COMP-1",
				EntryKind: EntryKindExpenseBill,
				Today:     "2026-10-16",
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
			},
			wantPrimaryRef:   "DEVP/INZI260730-01/30.07.26",
			wantRefDate:      "2026-10-16",
			wantRemoteID:     "IMPMGR-EXP-COMP-1-INV-232-BILL",
			wantGrossINR:     19855,
			wantNetPartyINR:  19518,
			wantPartyRefType: "New Ref",
			wantPartyPurpose: ExpensePurposeNew,
			wantDriftWarning: true, // 19855 vs RoundNearestRupee(1985586)/100 = 19856
			wantLines: []expectedBillLine{
				{ledger: "LCL Charges", drCr: "Dr", amountINR: 16827, isBillwise: true, allocRefNo: "DEVP/INZI260730-01/30.07.26", allocRefType: "New Ref"},
				{ledger: "CGST Receivable", drCr: "Dr", amountINR: 1514, isBillwise: true, allocRefNo: "MAAGILI260900290/15.09.26", allocRefType: "New Ref"},
				{ledger: "SGST Receivable", drCr: "Dr", amountINR: 1514, isBillwise: true, allocRefNo: "MAAGILI260900290/15.09.26", allocRefType: "New Ref"},
				{ledger: "TDS - Contract", drCr: "Cr", amountINR: 337, isBillwise: false},
				{ledger: "TOTAL TRANSPORT", drCr: "Cr", amountINR: 19518, isBillwise: true},
			},
			checkCHA:          true,
			wantCHAPrimaryRef: "MAAGILI260900290/15.09.26/TDS",
			wantCHARefType:    "Agst Ref",
			wantCHAPurpose:    ExpensePurposeAdd,
			wantCHARefNo:      "377A/14.10.26",
			chaPendingBills: []TallyPendingBill{
				{Name: "377A/14.10.26", PendingRupees: 51684, IsDebit: false},
				{Name: "377A/14.10.26/TDS", PendingRupees: 876, IsDebit: true},
			},
		},
		{
			name: "9_Vch618_Movemax_Air_NearestRounding_And_DriftWarning",
			input: ExpenseMapperInput{
				CompanyID: "COMP-1",
				EntryKind: EntryKindExpenseBill,
				Today:     "2026-10-31",
				Invoice: models.ExpenseInvoice{
					ID:                "INV-618",
					ShipmentID:        "SH-618",
					ServiceProviderID: "SP-MM",
					InvoiceNo:         "MAA2627-12334",
					InvoiceDate:       "2026-10-29",
					Currency:          "INR",
					// DB holds truncated historical/stored total while lines hold 3176.96 CGST/SGST -> drift banner!
					TotalAmountPaise: 26464200,
					NetAmountPaise:   25947620,
					Lines: []models.ExpenseLine{
						makeExpenseLine("L1", "ET-AIR", "Air Freight", 25829000, 317696, 317696, 0, 516580, 200, true),
					},
				},
				Shipment: models.Shipment{
					ID:            "SH-618",
					InvoiceNumber: "KR-AIR-618",
					InvoiceDate:   "2026-10-25",
					ShipmentMode:  "AIR",
				},
				Supplier: models.Supplier{ShortName: "BS TECHNICS"},
				Settings: defaultExpenseSettings(),
				ProviderMapping: models.TallyServiceProviderMapping{
					ServiceProviderID: "SP-MM",
					TallyLedgerName:   "MOVEMAX LOGISTICS",
				},
				ExpenseTypeMappings: []models.TallyExpenseTypeMapping{
					{ExpenseTypeID: "ET-AIR", ShipmentMode: "Air", TallyExpenseLedger: "Freight & Transport - Import Air"},
				},
				PartyBillsLoaded: true,
			},
			wantPrimaryRef:   "MAA2627-12334/29.10.26",
			wantRefDate:      "2026-10-31",
			wantRemoteID:     "IMPMGR-EXP-COMP-1-INV-618-BILL",
			wantGrossINR:     264644,
			wantNetPartyINR:  259478,
			wantPartyRefType: "New Ref",
			wantPartyPurpose: ExpensePurposeNew,
			wantDriftWarning: true,
			wantLines: []expectedBillLine{
				{ledger: "Freight & Transport - Import Air", drCr: "Dr", amountINR: 258290, isBillwise: true, allocRefNo: "MAA2627-12334/29.10.26", allocRefType: "New Ref"},
				{ledger: "CGST Receivable", drCr: "Dr", amountINR: 3177, isBillwise: true, allocRefNo: "MAA2627-12334/29.10.26", allocRefType: "New Ref"},
				{ledger: "SGST Receivable", drCr: "Dr", amountINR: 3177, isBillwise: true, allocRefNo: "MAA2627-12334/29.10.26", allocRefType: "New Ref"},
				{ledger: "TDS - Contract", drCr: "Cr", amountINR: 5166, isBillwise: false},
				{ledger: "MOVEMAX LOGISTICS", drCr: "Cr", amountINR: 259478, isBillwise: true},
			},
		},
		{
			name: "10_Vch581_Movemax_Air_PartialGST",
			input: ExpenseMapperInput{
				CompanyID: "COMP-1",
				EntryKind: EntryKindExpenseBill,
				Today:     "2026-11-30",
				Invoice: models.ExpenseInvoice{
					ID:                "INV-581",
					ShipmentID:        "SH-581",
					ServiceProviderID: "SP-MM",
					InvoiceNo:         "MAA2627-12682",
					InvoiceDate:       "2026-11-29",
					Currency:          "INR",
					TotalAmountPaise:  43216800,
					NetAmountPaise:    42370332,
					Lines: []models.ExpenseLine{
						makeExpenseLine("L1", "ET-AIR", "Air Freight", 42323400, 446700, 446700, 0, 846468, 200, true),
					},
				},
				Shipment: models.Shipment{
					ID:            "SH-581",
					InvoiceNumber: "KR-AIR-581",
					InvoiceDate:   "2026-11-26",
					ShipmentMode:  "Air",
				},
				Supplier: models.Supplier{ShortName: "BS TECHNICS"},
				Settings: defaultExpenseSettings(),
				ProviderMapping: models.TallyServiceProviderMapping{
					ServiceProviderID: "SP-MM",
					TallyLedgerName:   "MOVEMAX LOGISTICS",
				},
				ExpenseTypeMappings: []models.TallyExpenseTypeMapping{
					{ExpenseTypeID: "ET-AIR", ShipmentMode: "Air", TallyExpenseLedger: "Freight & Transport - Import Air"},
				},
				PartyBillsLoaded: true,
			},
			wantPrimaryRef:   "MAA2627-12682/29.11.26",
			wantRefDate:      "2026-11-30",
			wantRemoteID:     "IMPMGR-EXP-COMP-1-INV-581-BILL",
			wantGrossINR:     432168,
			wantNetPartyINR:  423703,
			wantPartyRefType: "New Ref",
			wantPartyPurpose: ExpensePurposeNew,
			wantLines: []expectedBillLine{
				{ledger: "Freight & Transport - Import Air", drCr: "Dr", amountINR: 423234, isBillwise: true, allocRefNo: "MAA2627-12682/29.11.26", allocRefType: "New Ref"},
				{ledger: "CGST Receivable", drCr: "Dr", amountINR: 4467, isBillwise: true, allocRefNo: "MAA2627-12682/29.11.26", allocRefType: "New Ref"},
				{ledger: "SGST Receivable", drCr: "Dr", amountINR: 4467, isBillwise: true, allocRefNo: "MAA2627-12682/29.11.26", allocRefType: "New Ref"},
				{ledger: "TDS - Contract", drCr: "Cr", amountINR: 8465, isBillwise: false},
				{ledger: "MOVEMAX LOGISTICS", drCr: "Cr", amountINR: 423703, isBillwise: true},
			},
		},
		{
			name: "11_Vch57_JARK_Party_AgstRef_Advance_SETTLE",
			input: ExpenseMapperInput{
				CompanyID: "COMP-1",
				EntryKind: EntryKindExpenseBill,
				Today:     "2026-11-02",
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
					// Advance paid against vendor ref on Dr side
					{Name: "maasi26-27-09019/14.10.26", PendingRupees: 32340, IsDebit: true},
				},
			},
			wantPrimaryRef:   "BS-IZ260908L/08.09.26",
			wantRefDate:      "2026-11-02",
			wantRemoteID:     "IMPMGR-EXP-COMP-1-INV-57-BILL",
			wantGrossINR:     32340,
			wantNetPartyINR:  31792,
			wantPartyRefType: "Agst Ref",
			wantPartyPurpose: ExpensePurposeSettle,
			wantDriftWarning: true, // 32340 vs RoundNearestRupee(3233908)/100 = 32339
			wantLines: []expectedBillLine{
				{ledger: "LCL Charges", drCr: "Dr", amountINR: 27406, isBillwise: true, allocRefNo: "BS-IZ260908L/08.09.26", allocRefType: "New Ref"},
				{ledger: "CGST Receivable", drCr: "Dr", amountINR: 2467, isBillwise: true, allocRefNo: "MAASI26-27-09019/14.10.26", allocRefType: "New Ref"},
				{ledger: "SGST Receivable", drCr: "Dr", amountINR: 2467, isBillwise: true, allocRefNo: "MAASI26-27-09019/14.10.26", allocRefType: "New Ref"},
				{ledger: "TDS - Contract", drCr: "Cr", amountINR: 548, isBillwise: false},
				{ledger: "J-ARK GLOBAL", drCr: "Cr", amountINR: 31792, isBillwise: true},
			},
		},
		{
			name: "12a_Vch253_254_Yasuda_YLLIS_1to1_Split_CHA_AgstRef",
			input: ExpenseMapperInput{
				CompanyID: "COMP-1",
				EntryKind: EntryKindExpenseBill,
				Today:     "2026-11-18",
				Invoice: models.ExpenseInvoice{
					ID:                      "INV-253-Y",
					ShipmentID:              "SH-253",
					ServiceProviderID:       "SP-YASUDA",
					InvoiceNo:               "YLLIS102602591",
					InvoiceDate:             "2026-09-16",
					Currency:                "INR",
					IsPaidByClearingAgent:   true,
					ClearingAgentID:         "SP-MANTHRA",
					CHAReimburseInvoiceNo:   "468A",
					CHAReimburseInvoiceDate: "2026-11-16",
					TotalAmountPaise:        1950540,
					NetAmountPaise:          1917480,
					Lines: []models.ExpenseLine{
						makeExpenseLine("L1", "ET-LCL", "LCL Charges", 1653000, 148770, 148770, 0, 33060, 200, false),
					},
				},
				Shipment: models.Shipment{
					ID:            "SH-253",
					InvoiceNumber: "DEVP/INZI260827-01",
					InvoiceDate:   "2026-08-27",
					ShipmentMode:  "LCL",
				},
				Supplier: models.Supplier{ShortName: "DEVP"},
				Settings: defaultExpenseSettings(),
				ProviderMapping: models.TallyServiceProviderMapping{
					ServiceProviderID: "SP-YASUDA",
					TallyLedgerName:   "YASUDA LOGISTICS",
				},
				ClearingAgentMapping: manthraMapping,
				ExpenseTypeMappings: []models.TallyExpenseTypeMapping{
					{ExpenseTypeID: "ET-LCL", ShipmentMode: "", TallyExpenseLedger: "LCL Charges"},
				},
				PartyBillsLoaded: true,
				CHABillsLoaded:   true,
			},
			wantPrimaryRef:   "DEVP/INZI260827-01/27.08.26",
			wantRefDate:      "2026-11-18",
			wantRemoteID:     "IMPMGR-EXP-COMP-1-INV-253-Y-BILL",
			wantGrossINR:     19506,
			wantNetPartyINR:  19175,
			wantPartyRefType: "New Ref",
			wantPartyPurpose: ExpensePurposeNew,
			wantDriftWarning: true, // 19506 vs RoundNearestRupee(1950540)/100 = 19505
			wantLines: []expectedBillLine{
				{ledger: "LCL Charges", drCr: "Dr", amountINR: 16530, isBillwise: true, allocRefNo: "DEVP/INZI260827-01/27.08.26", allocRefType: "New Ref"},
				{ledger: "CGST Receivable", drCr: "Dr", amountINR: 1488, isBillwise: true, allocRefNo: "YLLIS102602591/16.09.26", allocRefType: "New Ref"},
				{ledger: "SGST Receivable", drCr: "Dr", amountINR: 1488, isBillwise: true, allocRefNo: "YLLIS102602591/16.09.26", allocRefType: "New Ref"},
				{ledger: "TDS - Contract", drCr: "Cr", amountINR: 331, isBillwise: false},
				{ledger: "YASUDA LOGISTICS", drCr: "Cr", amountINR: 19175, isBillwise: true},
			},
			checkCHA:          true,
			wantCHAPrimaryRef: "YLLIS102602591/16.09.26/TDS",
			wantCHARefType:    "Agst Ref",
			wantCHAPurpose:    ExpensePurposeAdd,
			wantCHARefNo:      "468A/16.11.26",
			chaPendingBills: []TallyPendingBill{
				{Name: "468A/16.11.26", PendingRupees: 40000, IsDebit: false},
				{Name: "468A/16.11.26/TDS", PendingRupees: 500, IsDebit: true},
			},
		},
		{
			name: "12b_Vch253_254_Yasuda_TLLIS_1to1_Split_CHA_AgstRef",
			input: ExpenseMapperInput{
				CompanyID: "COMP-1",
				EntryKind: EntryKindExpenseBill,
				Today:     "2026-11-18",
				Invoice: models.ExpenseInvoice{
					ID:                      "INV-253-T",
					ShipmentID:              "SH-253",
					ServiceProviderID:       "SP-YASUDA",
					InvoiceNo:               "TLLIS102603590",
					InvoiceDate:             "2026-11-11",
					Currency:                "INR",
					IsPaidByClearingAgent:   true,
					ClearingAgentID:         "SP-MANTHRA",
					CHAReimburseInvoiceNo:   "468A",
					CHAReimburseInvoiceDate: "2026-11-16",
					TotalAmountPaise:        295000,
					NetAmountPaise:          290000,
					Lines: []models.ExpenseLine{
						makeExpenseLine("L1", "ET-LCL", "LCL Charges", 250000, 22500, 22500, 0, 5000, 200, false),
					},
				},
				Shipment: models.Shipment{
					ID:            "SH-253",
					InvoiceNumber: "DEVP/INZI260827-01",
					InvoiceDate:   "2026-08-27",
					ShipmentMode:  "LCL",
				},
				Supplier: models.Supplier{ShortName: "DEVP"},
				Settings: defaultExpenseSettings(),
				ProviderMapping: models.TallyServiceProviderMapping{
					ServiceProviderID: "SP-YASUDA",
					TallyLedgerName:   "YASUDA LOGISTICS",
				},
				ClearingAgentMapping: manthraMapping,
				ExpenseTypeMappings: []models.TallyExpenseTypeMapping{
					{ExpenseTypeID: "ET-LCL", ShipmentMode: "", TallyExpenseLedger: "LCL Charges"},
				},
				PartyBillsLoaded: true,
				CHABillsLoaded:   true,
			},
			wantPrimaryRef:   "DEVP/INZI260827-01/27.08.26",
			wantRefDate:      "2026-11-18",
			wantRemoteID:     "IMPMGR-EXP-COMP-1-INV-253-T-BILL",
			wantGrossINR:     2950,
			wantNetPartyINR:  2900,
			wantPartyRefType: "New Ref",
			wantPartyPurpose: ExpensePurposeNew,
			wantLines: []expectedBillLine{
				{ledger: "LCL Charges", drCr: "Dr", amountINR: 2500, isBillwise: true, allocRefNo: "DEVP/INZI260827-01/27.08.26", allocRefType: "New Ref"},
				{ledger: "CGST Receivable", drCr: "Dr", amountINR: 225, isBillwise: true, allocRefNo: "TLLIS102603590/11.11.26", allocRefType: "New Ref"},
				{ledger: "SGST Receivable", drCr: "Dr", amountINR: 225, isBillwise: true, allocRefNo: "TLLIS102603590/11.11.26", allocRefType: "New Ref"},
				{ledger: "TDS - Contract", drCr: "Cr", amountINR: 50, isBillwise: false},
				{ledger: "YASUDA LOGISTICS", drCr: "Cr", amountINR: 2900, isBillwise: true},
			},
			checkCHA:          true,
			wantCHAPrimaryRef: "TLLIS102603590/11.11.26/TDS",
			wantCHARefType:    "Agst Ref",
			wantCHAPurpose:    ExpensePurposeAdd,
			wantCHARefNo:      "468A/16.11.26",
			chaPendingBills: []TallyPendingBill{
				{Name: "468A/16.11.26", PendingRupees: 40000, IsDebit: false},
				{Name: "468A/16.11.26/TDS", PendingRupees: 500, IsDebit: true},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			billPrev, err := BuildExpenseVoucherPreview(tc.input)
			if err != nil {
				t.Fatalf("BuildExpenseVoucherPreview(BILL) error: %v", err)
			}
			assertBalancedPreview(t, billPrev)

			if billPrev.PrimaryRefNo != tc.wantPrimaryRef {
				t.Fatalf("PrimaryRefNo = %q, want %q", billPrev.PrimaryRefNo, tc.wantPrimaryRef)
			}
			if billPrev.ReferenceDateNormalized != tc.wantRefDate || billPrev.ReferenceDateNormalized != billPrev.VoucherDate {
				t.Fatalf("ReferenceDateNormalized=%q VoucherDate=%q, want %q", billPrev.ReferenceDateNormalized, billPrev.VoucherDate, tc.wantRefDate)
			}
			if billPrev.RemoteID != tc.wantRemoteID {
				t.Fatalf("RemoteID = %q, want %q", billPrev.RemoteID, tc.wantRemoteID)
			}
			if billPrev.TotalAmountINR != tc.wantGrossINR {
				t.Fatalf("TotalAmountINR = %d, want %d", billPrev.TotalAmountINR, tc.wantGrossINR)
			}
			if billPrev.RefType != tc.wantPartyRefType {
				t.Fatalf("RefType = %q, want %q", billPrev.RefType, tc.wantPartyRefType)
			}
			if len(billPrev.Lines) != len(tc.wantLines) {
				t.Fatalf("got %d lines, want %d: %+v", len(billPrev.Lines), len(tc.wantLines), billPrev.Lines)
			}
			for i, wl := range tc.wantLines {
				got := billPrev.Lines[i]
				if got.Ledger != wl.ledger || got.DrCr != wl.drCr || got.AmountINR != wl.amountINR || got.IsBillwiseOn != wl.isBillwise {
					t.Fatalf("line[%d] mismatch: got %+v, want %+v", i, got, wl)
				}
				if wl.allocRefNo != "" {
					if len(got.BillAllocations) != 1 || got.BillAllocations[0].RefNo != wl.allocRefNo || got.BillAllocations[0].RefType != wl.allocRefType || got.BillAllocations[0].AmountINR != wl.amountINR {
						t.Fatalf("line[%d] allocations mismatch: got %+v", i, got.BillAllocations)
					}
				} else if !wl.isBillwise && len(got.BillAllocations) != 0 {
					t.Fatalf("line[%d] expected no BillAllocations when IsBillwiseOn=false, got %+v", i, got.BillAllocations)
				}
			}

			partyLine := billPrev.Lines[len(billPrev.Lines)-1]
			if !partyLine.IsPartyLedger || partyLine.AmountINR != tc.wantNetPartyINR {
				t.Fatalf("party line mismatch: %+v (want net %d)", partyLine, tc.wantNetPartyINR)
			}
			if len(partyLine.BillAllocations) != 2 {
				t.Fatalf("expected 2 party BillAllocations, got %+v", partyLine.BillAllocations)
			}
			if partyLine.BillAllocations[0].RefType != tc.wantPartyRefType || partyLine.BillAllocations[0].Purpose != tc.wantPartyPurpose || partyLine.BillAllocations[0].AmountINR != tc.wantGrossINR || partyLine.BillAllocations[0].DrCr != "Cr" {
				t.Fatalf("party gross allocation mismatch: %+v", partyLine.BillAllocations[0])
			}
			if partyLine.BillAllocations[1].RefType != tc.wantPartyRefType || partyLine.BillAllocations[1].Purpose != tc.wantPartyPurpose || partyLine.BillAllocations[1].DrCr != "Dr" || !strings.HasSuffix(partyLine.BillAllocations[1].RefNo, "/TDS") {
				t.Fatalf("party TDS allocation mismatch: %+v", partyLine.BillAllocations[1])
			}

			hasDriftWarning := false
			for _, w := range billPrev.Warnings {
				if strings.Contains(strings.ToLower(w), "rounding") || strings.Contains(strings.ToLower(w), "differs") {
					hasDriftWarning = true
				}
			}
			if hasDriftWarning != tc.wantDriftWarning {
				t.Fatalf("drift warning present=%v, want %v (warnings=%v)", hasDriftWarning, tc.wantDriftWarning, billPrev.Warnings)
			}

			if tc.checkCHA {
				chaIn := tc.input
				chaIn.EntryKind = EntryKindExpenseCHAReimb
				chaIn.PendingCHABills = tc.chaPendingBills
				chaPrev, err := BuildExpenseVoucherPreview(chaIn)
				if err != nil {
					t.Fatalf("BuildExpenseVoucherPreview(CHA) error: %v", err)
				}
				assertBalancedPreview(t, chaPrev)
				if chaPrev.PrimaryRefNo != tc.wantCHAPrimaryRef {
					t.Fatalf("CHA PrimaryRefNo = %q, want %q", chaPrev.PrimaryRefNo, tc.wantCHAPrimaryRef)
				}
				if chaPrev.ReferenceDateNormalized != tc.wantRefDate || chaPrev.ReferenceDateNormalized != chaPrev.VoucherDate {
					t.Fatalf("CHA ReferenceDateNormalized=%q VoucherDate=%q, want %q", chaPrev.ReferenceDateNormalized, chaPrev.VoucherDate, tc.wantRefDate)
				}
				if chaPrev.TotalAmountINR != tc.wantNetPartyINR {
					t.Fatalf("CHA TotalAmountINR = %d, want %d", chaPrev.TotalAmountINR, tc.wantNetPartyINR)
				}
				if chaPrev.Narration != billPrev.Narration {
					t.Fatalf("CHA Narration %q != Bill Narration %q", chaPrev.Narration, billPrev.Narration)
				}
				if len(chaPrev.Lines) != 2 {
					t.Fatalf("expected 2 CHA lines, got %+v", chaPrev.Lines)
				}
				vendorLine := chaPrev.Lines[0]
				chaLine := chaPrev.Lines[1]
				if vendorLine.DrCr != "Dr" || vendorLine.AmountINR != tc.wantNetPartyINR || len(vendorLine.BillAllocations) != 2 {
					t.Fatalf("CHA vendor line mismatch: %+v", vendorLine)
				}
				if vendorLine.BillAllocations[0].RefType != "Agst Ref" || vendorLine.BillAllocations[0].Purpose != ExpensePurposeSettle || vendorLine.BillAllocations[0].DrCr != "Dr" || vendorLine.BillAllocations[0].AmountINR != tc.wantGrossINR {
					t.Fatalf("CHA vendor gross allocation mismatch: %+v", vendorLine.BillAllocations[0])
				}
				if vendorLine.BillAllocations[1].RefType != "Agst Ref" || vendorLine.BillAllocations[1].Purpose != ExpensePurposeSettle || vendorLine.BillAllocations[1].DrCr != "Cr" {
					t.Fatalf("CHA vendor TDS allocation mismatch: %+v", vendorLine.BillAllocations[1])
				}
				if !chaLine.IsPartyLedger || chaLine.DrCr != "Cr" || chaLine.AmountINR != tc.wantNetPartyINR || len(chaLine.BillAllocations) != 2 {
					t.Fatalf("CHA party line mismatch: %+v", chaLine)
				}
				if chaLine.BillAllocations[0].RefNo != tc.wantCHARefNo || chaLine.BillAllocations[0].RefType != tc.wantCHARefType || chaLine.BillAllocations[0].Purpose != tc.wantCHAPurpose || chaLine.BillAllocations[0].DrCr != "Cr" || chaLine.BillAllocations[0].AmountINR != tc.wantGrossINR {
					t.Fatalf("CHA gross allocation mismatch: %+v", chaLine.BillAllocations[0])
				}
				if chaLine.BillAllocations[1].RefNo != tc.wantCHARefNo+"/TDS" || chaLine.BillAllocations[1].RefType != tc.wantCHARefType || chaLine.BillAllocations[1].Purpose != tc.wantCHAPurpose || chaLine.BillAllocations[1].DrCr != "Dr" {
					t.Fatalf("CHA TDS allocation mismatch: %+v", chaLine.BillAllocations[1])
				}
			}
		})
	}
}

func TestBuildExpenseVoucher_LineGroupingAndRoundOff(t *testing.T) {
	// Two lines resolving to the same Tally ledger in first-occurrence order + negative round-off
	in := ExpenseMapperInput{
		CompanyID: "COMP-1",
		EntryKind: EntryKindExpenseBill,
		Today:     "2026-11-10",
		Invoice: models.ExpenseInvoice{
			ID:                "INV-GRP",
			ShipmentID:        "SH-1",
			ServiceProviderID: "SP-1",
			InvoiceNo:         "V-100",
			InvoiceDate:       "2026-11-05",
			Currency:          "INR",
			RoundOffPaise:     -100, // -1 INR -> Cr Round Off 1
			TotalAmountPaise:  117900,
			NetAmountPaise:    115900,
			Lines: []models.ExpenseLine{
				makeExpenseLine("L1", "ET-1", "Handling", 60000, 5400, 5400, 0, 1200, 200, false),
				makeExpenseLine("L2", "ET-2", "CFS", 20000, 1800, 1800, 0, 400, 200, false),
				makeExpenseLine("L3", "ET-3", "Documentation", 20000, 1800, 1800, 0, 400, 200, false),
			},
		},
		Shipment: models.Shipment{
			ID:            "SH-1",
			InvoiceNumber: "S-100",
			InvoiceDate:   "2026-11-01",
			ShipmentMode:  "LCL",
		},
		Supplier: models.Supplier{ShortName: "ACME"},
		Settings: defaultExpenseSettings(),
		ProviderMapping: models.TallyServiceProviderMapping{
			ServiceProviderID: "SP-1",
			TallyLedgerName:   "Vendor One",
		},
		ExpenseTypeMappings: []models.TallyExpenseTypeMapping{
			{ExpenseTypeID: "ET-1", TallyExpenseLedger: "LCL Charges", NarrationLabel: "LCL Handling"},
			{ExpenseTypeID: "ET-2", TallyExpenseLedger: "CFS Charges", NarrationLabel: "CFS"},
			{ExpenseTypeID: "ET-3", TallyExpenseLedger: "LCL Charges", NarrationLabel: "LCL Handling"},
		},
		PartyBillsLoaded: true,
	}

	prev, err := BuildExpenseVoucherPreview(in)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertBalancedPreview(t, prev)

	// First-occurrence order: LCL Charges (600+200=800), then CFS Charges (200)
	if prev.Lines[0].Ledger != "LCL Charges" || prev.Lines[0].AmountINR != 800 {
		t.Fatalf("expected merged LCL Charges = 800 first, got %+v", prev.Lines[0])
	}
	if len(prev.Lines[0].BillAllocations) != 1 || prev.Lines[0].BillAllocations[0].AmountINR != 800 || prev.Lines[0].BillAllocations[0].RefNo != "S-100/01.11.26" {
		t.Fatalf("expected 1 merged allocation of 800 on LCL Charges, got %+v", prev.Lines[0].BillAllocations)
	}
	if prev.Lines[1].Ledger != "CFS Charges" || prev.Lines[1].AmountINR != 200 {
		t.Fatalf("expected CFS Charges = 200 second, got %+v", prev.Lines[1])
	}
	roundOff := findLineByLedger(prev.Lines, "Round Off")
	if roundOff == nil || roundOff.DrCr != "Cr" || roundOff.AmountINR != 1 {
		t.Fatalf("expected Cr Round Off = 1, got %+v", roundOff)
	}
	// GrossINR = 800 + 200 + 90 + 90 - 1 = 1179; TDS = 20; Net = 1159
	if prev.TotalAmountINR != 1179 || prev.TotalDrINR != 1180 || prev.TotalCrINR != 1180 {
		t.Fatalf("unexpected totals: Total=%d Dr=%d Cr=%d", prev.TotalAmountINR, prev.TotalDrINR, prev.TotalCrINR)
	}
}

func TestResolveExpenseLineRefSource_AirCaseInsensitive(t *testing.T) {
	cases := []struct {
		setting  string
		provider string
		mode     string
		want     string
	}{
		{RefSourceAuto, RefSourceInherit, "Air", RefSourceVendorInvoice},
		{RefSourceAuto, RefSourceInherit, "AIR", RefSourceVendorInvoice},
		{RefSourceAuto, "", " air ", RefSourceVendorInvoice},
		{RefSourceAuto, RefSourceInherit, "FCL", RefSourceShipmentInvoice},
		{RefSourceAuto, RefSourceInherit, "LCL", RefSourceShipmentInvoice},
		{RefSourceAuto, RefSourceInherit, "Sea", RefSourceShipmentInvoice},
		{RefSourceAuto, RefSourceInherit, "DHL", RefSourceShipmentInvoice},
		{RefSourceAuto, RefSourceInherit, "", RefSourceShipmentInvoice},
		// Provider override beats AUTO and explicit settings
		{RefSourceAuto, RefSourceShipmentInvoice, "Air", RefSourceShipmentInvoice},
		{RefSourceAuto, RefSourceVendorInvoice, "FCL", RefSourceVendorInvoice},
		{RefSourceVendorInvoice, RefSourceShipmentInvoice, "Air", RefSourceShipmentInvoice},
		{RefSourceShipmentInvoice, RefSourceInherit, "Air", RefSourceShipmentInvoice},
	}

	for _, tc := range cases {
		got := ResolveExpenseLineRefSource(tc.setting, tc.provider, tc.mode)
		if got != tc.want {
			t.Errorf("ResolveExpenseLineRefSource(%q, %q, %q) = %q, want %q", tc.setting, tc.provider, tc.mode, got, tc.want)
		}
	}
}

func TestResolveExpenseLedgerMapping_ModeFallback(t *testing.T) {
	mappings := []models.TallyExpenseTypeMapping{
		{ID: "m1", ExpenseTypeID: "ET-WH", ShipmentMode: "", TallyExpenseLedger: "Warehouse Charges-General"},
		{ID: "m2", ExpenseTypeID: "ET-WH", ShipmentMode: "Air", TallyExpenseLedger: "Warehouse Charges-Air"},
		{ID: "m3", ExpenseTypeID: "ET-WH", ShipmentMode: "LCL", TallyExpenseLedger: "Warehouse Charges-LCL"},
	}

	// Case-insensitive "AIR" matches "Air"
	m, ok := ResolveExpenseLedgerMapping(mappings, "ET-WH", "AIR")
	if !ok || m.TallyExpenseLedger != "Warehouse Charges-Air" {
		t.Fatalf("expected Warehouse Charges-Air for AIR, got (%+v, %v)", m, ok)
	}

	// Unmatched mode "FCL" falls back to ""
	m, ok = ResolveExpenseLedgerMapping(mappings, "ET-WH", "FCL")
	if !ok || m.TallyExpenseLedger != "Warehouse Charges-General" {
		t.Fatalf("expected fallback Warehouse Charges-General for FCL, got (%+v, %v)", m, ok)
	}

	// Unknown expense type returns false
	if _, ok := ResolveExpenseLedgerMapping(mappings, "ET-UNKNOWN", "Air"); ok {
		t.Fatalf("expected false for unmapped expense type")
	}

	// Fallback only missing when no "" row exists
	airOnly := []models.TallyExpenseTypeMapping{
		{ID: "m2", ExpenseTypeID: "ET-WH", ShipmentMode: "Air", TallyExpenseLedger: "Warehouse Charges-Air"},
	}
	if _, ok := ResolveExpenseLedgerMapping(airOnly, "ET-WH", "LCL"); ok {
		t.Fatalf("expected false when neither mode nor fallback exists")
	}
}

func TestFormatExpenseNarration_BracketedClauseOmission(t *testing.T) {
	// Full narration with unique deduplicated labels
	full := FormatExpenseNarration("", ExpenseNarrationData{
		ExpenseLabels: []string{"Warehouse Charges", "Warehouse Charges", "Transport Charges"},
		Supplier:      "BS TECHNICS",
		ShipInvRef:    "INV-01/01.10.26",
		BOERef:        "4808561/03.11.26",
		BaseINR:       10000,
		GrossINR:      11800,
		TDSRate:       2,
		TDSINR:        200,
	})
	wantFull := "Warehouse Charges, Transport Charges for BS TECHNICS INVOICE NO INV-01/01.10.26 BOE No 4808561/03.11.26 and TDS deducted @ 2% on Rs 10000 Rs 200"
	if full != wantFull {
		t.Fatalf("full narration mismatch:\n got: %q\nwant: %q", full, wantFull)
	}

	// Missing BOERef drops [ BOE No {BOERef}]
	noBOE := FormatExpenseNarration("", ExpenseNarrationData{
		ExpenseLabels: []string{"Container Charges"},
		Supplier:      "INZI KOREA",
		ShipInvRef:    "INV-02/05.10.26",
		BOERef:        "",
		BaseINR:       29110,
		GrossINR:      34350,
		TDSRate:       2,
		TDSINR:        582,
	})
	wantNoBOE := "Container Charges for INZI KOREA INVOICE NO INV-02/05.10.26 and TDS deducted @ 2% on Rs 29110 Rs 582"
	if noBOE != wantNoBOE {
		t.Fatalf("noBOE narration mismatch:\n got: %q\nwant: %q", noBOE, wantNoBOE)
	}

	// TDSINR == 0 drops [ and TDS deducted ...]
	noTDS := FormatExpenseNarration("", ExpenseNarrationData{
		ExpenseLabels: []string{"Container Charges"},
		Supplier:      "INZI KOREA",
		ShipInvRef:    "INV-02/05.10.26",
		BOERef:        "1234567/10.10.26",
		BaseINR:       29110,
		GrossINR:      34350,
		TDSRate:       0,
		TDSINR:        0,
	})
	wantNoTDS := "Container Charges for INZI KOREA INVOICE NO INV-02/05.10.26 BOE No 1234567/10.10.26"
	if noTDS != wantNoTDS {
		t.Fatalf("noTDS narration mismatch:\n got: %q\nwant: %q", noTDS, wantNoTDS)
	}

	// Custom per-vendor template
	custom := FormatExpenseNarration("Container Charges Paid for {Supplier} INVOICE NO {ShipInvRef} for Rs{GrossINR}", ExpenseNarrationData{
		Supplier:   "INZI",
		ShipInvRef: "S1/01.01.26",
		GrossINR:   34350,
	})
	if custom != "Container Charges Paid for INZI INVOICE NO S1/01.01.26 for Rs34350" {
		t.Fatalf("custom narration mismatch: %q", custom)
	}
}

func TestEvaluateExpenseEligibility_NonINRAndMissingCHA(t *testing.T) {
	valid := models.ExpenseInvoice{
		ID:                    "INV-1",
		InvoiceNo:             "V-1",
		InvoiceDate:           "2026-11-01",
		Currency:              "INR",
		NetAmountPaise:        100000,
		IsPaidByClearingAgent: false,
		Lines:                 []models.ExpenseLine{{ID: "L1", AmountPaise: 100000}},
	}
	if ok, reason := EvaluateExpenseEligibility(valid, true); !ok || reason != "Ready" {
		t.Fatalf("expected (true, Ready), got (%v, %q)", ok, reason)
	}

	// Non-INR rejected
	usd := valid
	usd.Currency = "USD"
	if ok, reason := EvaluateExpenseEligibility(usd, true); ok || reason != "Non-INR Unsupported" {
		t.Fatalf("expected (false, Non-INR Unsupported), got (%v, %q)", ok, reason)
	}

	// Missing lines or zero net rejected
	noLines := valid
	noLines.Lines = nil
	if ok, reason := EvaluateExpenseEligibility(noLines, true); ok || reason != "Invalid Amount" {
		t.Fatalf("expected (false, Invalid Amount), got (%v, %q)", ok, reason)
	}

	// Missing vendor invoice date/no rejected
	badDate := valid
	badDate.InvoiceDate = "not-a-date"
	if ok, reason := EvaluateExpenseEligibility(badDate, true); ok || reason != "Missing Invoice Date/No" {
		t.Fatalf("expected (false, Missing Invoice Date/No), got (%v, %q)", ok, reason)
	}

	// CHA without cha_reimburse_invoice_no rejected
	chaMissingNo := valid
	chaMissingNo.IsPaidByClearingAgent = true
	chaMissingNo.ClearingAgentID = "SP-CHA"
	chaMissingNo.CHAReimburseInvoiceNo = ""
	chaMissingNo.CHAReimburseInvoiceDate = "2026-11-05"
	if ok, reason := EvaluateExpenseEligibility(chaMissingNo, true); ok || reason != "Missing CHA Reimburse Info" {
		t.Fatalf("expected (false, Missing CHA Reimburse Info), got (%v, %q)", ok, reason)
	}

	// CHA with invalid chaDateValid rejected
	chaBadDate := chaMissingNo
	chaBadDate.CHAReimburseInvoiceNo = "377A"
	if ok, reason := EvaluateExpenseEligibility(chaBadDate, false); ok || reason != "Missing CHA Reimburse Info" {
		t.Fatalf("expected (false, Missing CHA Reimburse Info), got (%v, %q)", ok, reason)
	}

	// CHA with empty cha_reimburse_invoice_date rejected even when caller passes chaDateValid=true
	chaMissingDate := chaMissingNo
	chaMissingDate.CHAReimburseInvoiceNo = "377A"
	chaMissingDate.CHAReimburseInvoiceDate = "   "
	if ok, reason := EvaluateExpenseEligibility(chaMissingDate, true); ok || reason != "Missing CHA Reimburse Info" {
		t.Fatalf("expected (false, Missing CHA Reimburse Info), got (%v, %q)", ok, reason)
	}
}

func TestComputeExpenseSourceHash_IncludesProviderShipmentCurrency(t *testing.T) {
	base := ExpenseMapperInput{
		CompanyID: "COMP-1",
		EntryKind: EntryKindExpenseBill,
		Today:     "2026-11-10",
		Invoice: models.ExpenseInvoice{
			ID:                "INV-HASH",
			ShipmentID:        "SH-1",
			ServiceProviderID: "SP-1",
			InvoiceNo:         "V-1",
			InvoiceDate:       "2026-11-01",
			Currency:          "INR",
			TotalAmountPaise:  118000,
			NetAmountPaise:    116000,
			Lines: []models.ExpenseLine{
				makeExpenseLine("L1", "ET-1", "LCL", 100000, 9000, 9000, 0, 2000, 200, false),
			},
		},
		Shipment: models.Shipment{ID: "SH-1", InvoiceNumber: "S-1", InvoiceDate: "2026-10-25", ShipmentMode: "LCL"},
		Supplier: models.Supplier{ShortName: "SUP"},
		Settings: defaultExpenseSettings(),
		ProviderMapping: models.TallyServiceProviderMapping{
			ServiceProviderID: "SP-1",
			TallyLedgerName:   "Vendor 1",
		},
		ExpenseTypeMappings: []models.TallyExpenseTypeMapping{
			{ExpenseTypeID: "ET-1", TallyExpenseLedger: "LCL Charges"},
		},
		PartyBillsLoaded: true,
	}

	basePrev, err := BuildExpenseVoucherPreview(base)
	if err != nil {
		t.Fatalf("base BuildExpenseVoucherPreview failed: %v", err)
	}

	// Mutating Preview overrides leaves SourceHash unchanged
	edited := base
	edited.VoucherDateOverride = "2026-11-20"
	edited.PrimaryRefNoOverride = "OVERRIDE-REF/01"
	edited.NarrationOverride = "Operator custom narration"
	edited.PartyRefTypeOverride = "Agst Ref"
	editedPrev, err := BuildExpenseVoucherPreview(edited)
	if err != nil {
		t.Fatalf("edited BuildExpenseVoucherPreview failed: %v", err)
	}
	if editedPrev.SourceHash != basePrev.SourceHash {
		t.Fatalf("expected SourceHash unchanged across preview overrides: base=%s edited=%s", basePrev.SourceHash, editedPrev.SourceHash)
	}

	// Mutating ServiceProviderID changes SourceHash
	spChanged := *basePrev.ExpenseSourceInputs
	spChanged.ServiceProviderID = "SP-2"
	if ComputeExpenseSourceHash(spChanged) == basePrev.SourceHash {
		t.Fatalf("expected SourceHash to change when ServiceProviderID changes")
	}

	// Mutating ShipmentID changes SourceHash
	shChanged := *basePrev.ExpenseSourceInputs
	shChanged.ShipmentID = "SH-2"
	if ComputeExpenseSourceHash(shChanged) == basePrev.SourceHash {
		t.Fatalf("expected SourceHash to change when ShipmentID changes")
	}

	// Mutating Currency changes SourceHash
	curChanged := *basePrev.ExpenseSourceInputs
	curChanged.Currency = "USD"
	if ComputeExpenseSourceHash(curChanged) == basePrev.SourceHash {
		t.Fatalf("expected SourceHash to change when Currency changes")
	}

	// Mutating any line amount changes SourceHash
	lineChanged := base
	lineChanged.Invoice.Lines = []models.ExpenseLine{
		makeExpenseLine("L1", "ET-1", "LCL", 100100, 9000, 9000, 0, 2000, 200, false),
	}
	linePrev, err := BuildExpenseVoucherPreview(lineChanged)
	if err != nil {
		t.Fatalf("lineChanged BuildExpenseVoucherPreview failed: %v", err)
	}
	if linePrev.SourceHash == basePrev.SourceHash {
		t.Fatalf("expected SourceHash to change when line AmountPaise changes")
	}
}

func TestBuildExpenseVoucher_EdgeCasesAndOverrides(t *testing.T) {
	// 1. Offline mode emits party advance reminder; CHA uses local fallback logs; missing BOE omits clause + warns;
	//    TDS==0 omits TDS line and /TDS allocation; positive RoundOff emits Dr Round Off; per-vendor TDSLedger & NarrationTemplate apply.
	in := ExpenseMapperInput{
		CompanyID: "COMP-1",
		EntryKind: EntryKindExpenseBill,
		Invoice: models.ExpenseInvoice{
			ID:                      "INV-EDGE",
			ShipmentID:              "SH-EDGE",
			ServiceProviderID:       "SP-EDGE",
			InvoiceNo:               "EDG/01",
			InvoiceDate:             "10/11/2026", // DMY legacy format
			Currency:                "INR",
			IsPaidByClearingAgent:   true,
			ClearingAgentID:         "SP-CHA",
			CHAReimburseInvoiceNo:   "CHA-99",
			CHAReimburseInvoiceDate: "12/11/2026",
			RoundOffPaise:           100, // +1 INR -> Dr Round Off 1
			TotalAmountPaise:        1180100,
			NetAmountPaise:          1180100,
			Lines: []models.ExpenseLine{
				makeExpenseLine("L1", "ET-1", "Consulting", 1000000, 90000, 90000, 0, 0, 0, false),
			},
		},
		Shipment: models.Shipment{
			ID:            "SH-EDGE",
			InvoiceNumber: "SH-99",
			InvoiceDate:   "2026-11-01",
			ShipmentMode:  "Sea",
		},
		Supplier: models.Supplier{SupplierName: "Full Supplier Pvt Ltd"},
		BOE:      nil,
		Settings: models.TallySettings{
			ExpenseDefaultVoucherDate: DefaultVoucherDateVendorInvoice,
		},
		ProviderMapping: models.TallyServiceProviderMapping{
			ServiceProviderID: "SP-EDGE",
			TallyLedgerName:   "Edge Vendor",
			TDSLedger:         "TDS - Professional 194J",
			NarrationTemplate: "Custom {ExpenseLabel} for {Supplier}[ BOE No {BOERef}] Gross {GrossINR}",
		},
		ClearingAgentMapping: models.TallyServiceProviderMapping{
			ServiceProviderID: "SP-CHA",
			TallyLedgerName:   "Edge CHA",
		},
		ExpenseTypeMappings: []models.TallyExpenseTypeMapping{
			{ExpenseTypeID: "ET-1", TallyExpenseLedger: "Professional Fees"},
		},
		PartyBillsLoaded: false, // offline -> emits vendor advance warning
	}

	billPrev, err := BuildExpenseVoucherPreview(in)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertBalancedPreview(t, billPrev)

	if billPrev.VoucherDate != "2026-11-10" || billPrev.ReferenceDateNormalized != "2026-11-10" {
		t.Fatalf("expected VENDOR_INVOICE voucher date 2026-11-10, got %q / %q", billPrev.VoucherDate, billPrev.ReferenceDateNormalized)
	}
	if billPrev.Narration != "Custom Professional Fees for Full Supplier Pvt Ltd Gross 11801" {
		t.Fatalf("unexpected custom narration with missing BOE: %q", billPrev.Narration)
	}
	roundOff := findLineByLedger(billPrev.Lines, "Round Off")
	if roundOff == nil || roundOff.DrCr != "Dr" || roundOff.AmountINR != 1 {
		t.Fatalf("expected Dr Round Off 1, got %+v", roundOff)
	}
	party := billPrev.Lines[len(billPrev.Lines)-1]
	if len(party.BillAllocations) != 1 || party.BillAllocations[0].AmountINR != 11801 {
		t.Fatalf("expected 1 party allocation when TDS==0, got %+v", party.BillAllocations)
	}

	var hasOfflineWarn, hasBOEWarn bool
	for _, w := range billPrev.Warnings {
		if strings.Contains(w, "Check the vendor ledger for advances") {
			hasOfflineWarn = true
		}
		if strings.Contains(w, "no linked BOE") {
			hasBOEWarn = true
		}
	}
	if !hasOfflineWarn || !hasBOEWarn {
		t.Fatalf("expected offline and missing BOE warnings, got %v", billPrev.Warnings)
	}

	// 2. CHA_INVOICE default voucher date + offline HasLocalCHARefLog fallback -> Agst Ref (ADD) + date warnings
	chaIn := in
	chaIn.EntryKind = EntryKindExpenseCHAReimb
	chaIn.Settings.ExpenseDefaultVoucherDate = DefaultVoucherDateCHAInvoice
	chaIn.HasLocalCHARefLog = true
	chaIn.VoucherDateOverride = "2026-11-08" // earlier than both vendor invoice (10th) and CHA invoice (12th) and Bill (10th)
	chaIn.BillVoucherDate = "2026-11-10"
	chaPrev, err := BuildExpenseVoucherPreview(chaIn)
	if err != nil {
		t.Fatalf("CHA BuildExpenseVoucherPreview failed: %v", err)
	}
	assertBalancedPreview(t, chaPrev)
	chaParty := chaPrev.Lines[1]
	if chaParty.RefType != "Agst Ref" || chaParty.Purpose != ExpensePurposeAdd {
		t.Fatalf("expected offline local log fallback to Agst Ref ADD, got (%q, %q)", chaParty.RefType, chaParty.Purpose)
	}
	if len(chaPrev.Warnings) < 3 {
		t.Fatalf("expected date warnings when CHA voucher date < vendor, CHA invoice, and Bill dates; got %v", chaPrev.Warnings)
	}

	// 3. Independent CHARef (Agst Ref) vs CHATDSRef (New Ref) when live pending bills has only CHARef
	indep := in
	indep.EntryKind = EntryKindExpenseCHAReimb
	indep.Invoice.Lines[0].TDSPaise = 20000
	indep.Invoice.Lines[0].TDSRateBP = 200
	indep.CHABillsLoaded = true
	indep.PendingCHABills = []TallyPendingBill{
		{Name: "CHA-99/12.11.26", PendingRupees: 10000, IsDebit: false},
	}
	indepPrev, err := BuildExpenseVoucherPreview(indep)
	if err != nil {
		t.Fatalf("indep CHA BuildExpenseVoucherPreview failed: %v", err)
	}
	assertBalancedPreview(t, indepPrev)
	indepCHALine := indepPrev.Lines[1]
	if indepCHALine.BillAllocations[0].RefType != "Agst Ref" || indepCHALine.BillAllocations[0].Purpose != ExpensePurposeAdd {
		t.Fatalf("expected CHARef Agst Ref ADD, got %+v", indepCHALine.BillAllocations[0])
	}
	if indepCHALine.BillAllocations[1].RefType != "New Ref" || indepCHALine.BillAllocations[1].Purpose != ExpensePurposeNew {
		t.Fatalf("expected CHATDSRef New Ref NEW when /TDS absent in PendingCHABills, got %+v", indepCHALine.BillAllocations[1])
	}

	// 4. Case-insensitive mergeBillAllocation keeps different RefNos separate and merges matching ones
	merged := mergeBillAllocation(nil, models.TallyVoucherBillAllocation{RefNo: "Ref-A", RefType: "New Ref", DrCr: "Dr", AmountINR: 100})
	merged = mergeBillAllocation(merged, models.TallyVoucherBillAllocation{RefNo: "ref-a", RefType: "new ref", DrCr: "Dr", AmountINR: 250})
	merged = mergeBillAllocation(merged, models.TallyVoucherBillAllocation{RefNo: "Ref-B", RefType: "New Ref", DrCr: "Dr", AmountINR: 50})
	if len(merged) != 2 || merged[0].AmountINR != 350 || merged[1].AmountINR != 50 {
		t.Fatalf("unexpected mergeBillAllocation result: %+v", merged)
	}

	// 5. BillAllocationOverrides updates specific RefType and Purpose
	ovIn := in
	ovIn.BillAllocationOverrides = []models.TallyExpenseBillAllocOverride{
		{Ledger: "Edge Vendor", RefNo: "EDG/01/10.11.26", RefType: "Agst Ref"},
	}
	ovPrev, err := BuildExpenseVoucherPreview(ovIn)
	if err != nil {
		t.Fatalf("override preview failed: %v", err)
	}
	ovParty := ovPrev.Lines[len(ovPrev.Lines)-1]
	if ovParty.RefType != "Agst Ref" || ovParty.Purpose != ExpensePurposeSettle || ovParty.BillAllocations[0].Purpose != ExpensePurposeSettle {
		t.Fatalf("expected override to update RefType and Purpose to SETTLE, got %+v", ovParty)
	}
}

func TestBuildExpenseVoucherPreview_OfflineReasonsAndSuppression(t *testing.T) {
	baseIn := ExpenseMapperInput{
		CompanyID: "COMP-1",
		EntryKind: EntryKindExpenseBill,
		Invoice: models.ExpenseInvoice{
			ID:                "EXP-OFF-1",
			ShipmentID:        "SHP-OFF-1",
			ServiceProviderID: "SP-OFF",
			InvoiceNo:         "INV-OFF-1",
			InvoiceDate:       "2026-11-10",
			Currency:          "INR",
			Lines: []models.ExpenseLine{
				{ExpenseTypeID: "ET-1", ExpenseTypeName: "Professional Fees", AmountPaise: 1000000},
			},
		},
		Shipment: models.Shipment{
			ID:            "SHP-OFF-1",
			InvoiceNumber: "SHP/01",
			InvoiceDate:   "2026-11-01",
			ShipmentMode:  "SEA_LCL",
		},
		ProviderMapping: models.TallyServiceProviderMapping{
			ServiceProviderID: "SP-OFF",
			TallyLedgerName:   "Offline Vendor",
		},
		ExpenseTypeMappings: []models.TallyExpenseTypeMapping{
			{ExpenseTypeID: "ET-1", TallyExpenseLedger: "Professional Fees"},
		},
		PartyBillsLoaded: false,
	}

	// 1. Empty PartyBillsOfflineReason -> clear "Tally Prime is offline" message
	prevDefault, err := BuildExpenseVoucherPreview(baseIn)
	if err != nil {
		t.Fatalf("default offline preview failed: %v", err)
	}
	if !strings.Contains(prevDefault.AutoRefReason, "Tally not connected") {
		t.Fatalf("expected AutoRefReason to mention Tally not connected, got %q", prevDefault.AutoRefReason)
	}
	if !slicesContainsSubstring(prevDefault.Warnings, "Tally Prime is offline") ||
		!slicesContainsSubstring(prevDefault.Warnings, "Check the vendor ledger for advances") {
		t.Fatalf("expected clear offline advance warning, got %v", prevDefault.Warnings)
	}

	// 2. Custom PartyBillsOfflineReason appears in AutoRefReason and Warnings
	customIn := baseIn
	customIn.PartyBillsOfflineReason = "Tally pending-bills lookup timed out"
	prevCustom, err := BuildExpenseVoucherPreview(customIn)
	if err != nil {
		t.Fatalf("custom offline preview failed: %v", err)
	}
	if !strings.Contains(prevCustom.AutoRefReason, "Tally pending-bills lookup timed out") {
		t.Fatalf("expected AutoRefReason to include custom reason, got %q", prevCustom.AutoRefReason)
	}
	if !slicesContainsSubstring(prevCustom.Warnings, "Tally pending-bills lookup timed out") {
		t.Fatalf("expected Warnings to include custom reason, got %v", prevCustom.Warnings)
	}

	// 3. Suppressed when vendor ledger has bill-by-bill disabled
	noBillwiseIn := baseIn
	noBillwiseIn.LedgerBillwise = map[string]bool{"offline vendor": false}
	prevNoBillwise, err := BuildExpenseVoucherPreview(noBillwiseIn)
	if err != nil {
		t.Fatalf("non-billwise preview failed: %v", err)
	}
	if slicesContainsSubstring(prevNoBillwise.Warnings, "Check the vendor ledger for advances") {
		t.Fatalf("expected advance warning suppressed when bill-by-bill is off, got %v", prevNoBillwise.Warnings)
	}

	// 4. Suppressed when vendor ledger is unmapped
	unmappedIn := baseIn
	unmappedIn.ProviderMapping.TallyLedgerName = ""
	prevUnmapped, err := BuildExpenseVoucherPreview(unmappedIn)
	if err != nil {
		t.Fatalf("unmapped vendor preview failed: %v", err)
	}
	if slicesContainsSubstring(prevUnmapped.Warnings, "Check the vendor ledger for advances") {
		t.Fatalf("expected advance warning suppressed when vendor ledger unmapped, got %v", prevUnmapped.Warnings)
	}
}

func slicesContainsSubstring(items []string, substr string) bool {
	for _, it := range items {
		if strings.Contains(it, substr) {
			return true
		}
	}
	return false
}
