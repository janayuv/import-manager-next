package expenses_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/expenses"
)

func TestDeriveCargoCategoryAndNormalizeIncoterm(t *testing.T) {
	cases := []struct {
		mode     string
		shipType string
		want     string
	}{
		{"Sea", "LCL", "LCL"},
		{"SEA", "lcl", "LCL"},
		{"LCL", "", "LCL"},
		{"Sea", "FCL", "FCL"},
		{"SEA", "fcl", "FCL"},
		{"FCL", "", "FCL"},
		{"Air", "Air Cargo", "AIR"},
		{"AIR", "", "AIR"},
		{"Courier", "Courier", "AIR"},
		{"DHL", "", "AIR"},
		{"", "DHL Express", "AIR"},
		{"Air", "Dutiable", "AIR"},
		{"Sea", "", ""},
		{"Road", "", ""},
		{"Rail", "Breakbulk", ""},
	}
	for _, tc := range cases {
		got := expenses.DeriveCargoCategory(tc.mode, tc.shipType)
		if got != tc.want {
			t.Errorf("DeriveCargoCategory(%q, %q) = %q, want %q", tc.mode, tc.shipType, got, tc.want)
		}
	}

	incCases := []struct {
		in   string
		want string
	}{
		{"CIF Chennai", "CIF"},
		{"  exw  ", "EXW"},
		{"fob", "FOB"},
		{"*", "*"},
		{"   ", ""},
	}
	for _, tc := range incCases {
		got := expenses.NormalizeIncoterm(tc.in)
		if got != tc.want {
			t.Errorf("NormalizeIncoterm(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestExpenseConditionRulesCRUDAndExemptIncoterms(t *testing.T) {
	rt := setupExpenseEnv(t)

	// Default exempt incoterms seeded by migration 0035
	exempt, err := rt.Expenses.ListExpenseCheckExemptIncoterms()
	if err != nil {
		t.Fatalf("ListExpenseCheckExemptIncoterms: %v", err)
	}
	if strings.Join(exempt, ",") != "DAP,DDP" {
		t.Fatalf("expected seeded exempt incoterms [DAP DDP], got %v", exempt)
	}

	// Reject whitespace-only or wildcard exempt incoterms
	if _, err := rt.Expenses.SetExpenseCheckExemptIncoterms([]string{"DDP", "   "}); err == nil {
		t.Fatalf("expected whitespace-only exempt incoterm to be rejected")
	}
	if _, err := rt.Expenses.SetExpenseCheckExemptIncoterms([]string{"*"}); err == nil {
		t.Fatalf("expected wildcard exempt incoterm to be rejected")
	}

	updatedExempt, err := rt.Expenses.SetExpenseCheckExemptIncoterms([]string{" ddp ", "DAP Chennai", "cip"})
	if err != nil {
		t.Fatalf("SetExpenseCheckExemptIncoterms: %v", err)
	}
	if strings.Join(updatedExempt, ",") != "CIP,DAP,DDP" {
		t.Fatalf("expected normalized [CIP DAP DDP], got %v", updatedExempt)
	}
	if _, err := rt.Expenses.SetExpenseCheckExemptIncoterms([]string{"DDP", "DAP"}); err != nil {
		t.Fatalf("restore exempt incoterms: %v", err)
	}

	et, err := rt.Expenses.CreateExpenseType(models.ExpenseTypeInput{
		Name:              "LCL Charges",
		DefaultCGSTRateBP: 900,
		DefaultSGSTRateBP: 900,
		IsActive:          true,
	})
	if err != nil {
		t.Fatalf("CreateExpenseType: %v", err)
	}
	sp, err := rt.Expenses.CreateServiceProvider(models.ServiceProviderInput{
		Name:  "Manthra Shipping",
		GSTIN: "33ANGPK4730Q1ZP",
	})
	if err != nil {
		t.Fatalf("CreateServiceProvider: %v", err)
	}

	// Reject whitespace-only incoterm and invalid cargo category
	if _, err := rt.Expenses.CreateExpenseConditionRule(models.ExpenseConditionRuleInput{
		CargoCategory: "LCL",
		Incoterm:      "   ",
		ExpenseTypeID: et.ID,
		IsRequired:    true,
		IsActive:      true,
	}); err == nil {
		t.Fatalf("expected whitespace-only incoterm to fail")
	}
	if _, err := rt.Expenses.CreateExpenseConditionRule(models.ExpenseConditionRuleInput{
		CargoCategory: "RAIL",
		Incoterm:      "*",
		ExpenseTypeID: et.ID,
		IsRequired:    true,
		IsActive:      true,
	}); err == nil {
		t.Fatalf("expected invalid cargo category to fail")
	}

	created, err := rt.Expenses.CreateExpenseConditionRule(models.ExpenseConditionRuleInput{
		CargoCategory:            "lcl",
		Incoterm:                 " exw port ",
		ExpenseTypeID:            et.ID,
		DefaultServiceProviderID: sp.ID,
		IsRequired:               true,
		SortOrder:                15,
		IsActive:                 true,
		Remarks:                  "LCL EXW test",
	})
	if err != nil {
		t.Fatalf("CreateExpenseConditionRule: %v", err)
	}
	if created.CargoCategory != "LCL" || created.Incoterm != "EXW" || created.DefaultServiceProviderID != sp.ID || !created.IsRequired || !created.IsActive {
		t.Fatalf("unexpected created rule: %+v", created)
	}

	// Duplicate active rule must be rejected
	if _, err := rt.Expenses.CreateExpenseConditionRule(models.ExpenseConditionRuleInput{
		CargoCategory: "LCL",
		Incoterm:      "EXW",
		ExpenseTypeID: et.ID,
		IsRequired:    true,
		IsActive:      true,
	}); err == nil {
		t.Fatalf("expected duplicate condition rule to fail")
	}

	// Update rule: reject whitespace incoterm, then valid update
	if _, err := rt.Expenses.UpdateExpenseConditionRule(created.ID, models.ExpenseConditionRuleInput{
		CargoCategory: "LCL",
		Incoterm:      "  ",
		ExpenseTypeID: et.ID,
	}); err == nil {
		t.Fatalf("expected UpdateExpenseConditionRule with whitespace incoterm to fail")
	}

	updated, err := rt.Expenses.UpdateExpenseConditionRule(created.ID, models.ExpenseConditionRuleInput{
		CargoCategory: "LCL",
		Incoterm:      "*",
		ExpenseTypeID: et.ID,
		IsRequired:    false,
		SortOrder:     25,
		IsActive:      true,
		Remarks:       "Updated",
	})
	if err != nil {
		t.Fatalf("UpdateExpenseConditionRule: %v", err)
	}
	if updated.Incoterm != "*" || updated.IsRequired || updated.SortOrder != 25 || updated.DefaultServiceProviderID != "" {
		t.Fatalf("unexpected updated rule: %+v", updated)
	}

	// Inactive expense type keeps rule in ListExpenseConditionRules (flagged) but skips it in checklist
	if _, err := rt.Expenses.UpdateExpenseType(et.ID, models.ExpenseTypeInput{
		Name:              et.Name,
		DefaultCGSTRateBP: 900,
		DefaultSGSTRateBP: 900,
		IsActive:          false,
	}); err != nil {
		t.Fatalf("deactivate expense type: %v", err)
	}
	listed, err := rt.Expenses.ListExpenseConditionRules()
	if err != nil {
		t.Fatalf("ListExpenseConditionRules: %v", err)
	}
	if len(listed) != 1 || listed[0].ExpenseTypeActive {
		t.Fatalf("expected 1 rule flagged ExpenseTypeActive=false, got %+v", listed)
	}
	preview, err := rt.Expenses.PreviewExpenseConditions("LCL", "CIF")
	if err != nil {
		t.Fatalf("PreviewExpenseConditions: %v", err)
	}
	if len(preview.Items) != 0 {
		t.Fatalf("expected inactive expense type to be skipped in checklist, got %+v", preview.Items)
	}

	// Delete rule and verify re-create succeeds
	if err := rt.Expenses.DeleteExpenseConditionRule(created.ID); err != nil {
		t.Fatalf("DeleteExpenseConditionRule: %v", err)
	}
	listedAfter, err := rt.Expenses.ListExpenseConditionRules()
	if err != nil {
		t.Fatalf("ListExpenseConditionRules after delete: %v", err)
	}
	if len(listedAfter) != 0 {
		t.Fatalf("expected 0 rules after delete, got %d", len(listedAfter))
	}

	// Reactivate expense type and verify specificity merge:
	// More specific rule (fewer '*') supplies default provider & sortOrder, while isRequired = any(rules)
	if _, err := rt.Expenses.UpdateExpenseType(et.ID, models.ExpenseTypeInput{
		Name:              et.Name,
		DefaultCGSTRateBP: 900,
		DefaultSGSTRateBP: 900,
		IsActive:          true,
	}); err != nil {
		t.Fatalf("reactivate expense type: %v", err)
	}
	sp2, err := rt.Expenses.CreateServiceProvider(models.ServiceProviderInput{
		Name:  "CU Global Logistics",
		GSTIN: "07AAJCC7180M1Z5",
	})
	if err != nil {
		t.Fatalf("CreateServiceProvider 2: %v", err)
	}
	if _, err := rt.Expenses.CreateExpenseConditionRule(models.ExpenseConditionRuleInput{
		CargoCategory:            "LCL",
		Incoterm:                 "*",
		ExpenseTypeID:            et.ID,
		DefaultServiceProviderID: sp.ID,
		IsRequired:               true,
		SortOrder:                5,
		IsActive:                 true,
	}); err != nil {
		t.Fatalf("create broad rule: %v", err)
	}
	if _, err := rt.Expenses.CreateExpenseConditionRule(models.ExpenseConditionRuleInput{
		CargoCategory:            "LCL",
		Incoterm:                 "EXW",
		ExpenseTypeID:            et.ID,
		DefaultServiceProviderID: sp2.ID,
		IsRequired:               false,
		SortOrder:                40,
		IsActive:                 true,
	}); err != nil {
		t.Fatalf("create specific rule: %v", err)
	}
	mergedPreview, err := rt.Expenses.PreviewExpenseConditions("LCL", "EXW")
	if err != nil {
		t.Fatalf("PreviewExpenseConditions merged: %v", err)
	}
	if len(mergedPreview.Items) != 1 {
		t.Fatalf("expected deduplicated 1 item, got %+v", mergedPreview.Items)
	}
	item := mergedPreview.Items[0]
	if !item.IsRequired || item.DefaultServiceProviderID != sp2.ID || item.SortOrder != 40 {
		t.Fatalf("expected isRequired=true from broad rule and provider=%s/sort=40 from specific rule, got %+v", sp2.ID, item)
	}
}

func TestExpenseConditionStandardPresetAndAdditiveMatching(t *testing.T) {
	rt := setupExpenseEnv(t)

	// Seed only 2 expense types first to verify preview/seed reports missing names without creating expense_types
	for _, name := range []string{"  clearing & forwarding lcl ", "LCL Charges"} {
		if _, err := rt.Expenses.CreateExpenseType(models.ExpenseTypeInput{
			Name:              name,
			DefaultCGSTRateBP: 900,
			DefaultSGSTRateBP: 900,
			IsActive:          true,
		}); err != nil {
			t.Fatalf("CreateExpenseType %q: %v", name, err)
		}
	}

	partialPreview, err := rt.Expenses.PreviewStandardExpenseConditionRules()
	if err != nil {
		t.Fatalf("PreviewStandardExpenseConditionRules partial: %v", err)
	}
	if len(partialPreview.ToCreate) != 2 || len(partialPreview.MissingExpenseTypes) != 11 {
		t.Fatalf("expected 2 ToCreate and 11 MissingExpenseTypes, got ToCreate=%d Missing=%d (%v)",
			len(partialPreview.ToCreate), len(partialPreview.MissingExpenseTypes), partialPreview.MissingExpenseTypes)
	}

	partialSeed, err := rt.Expenses.SeedStandardExpenseConditionRules()
	if err != nil {
		t.Fatalf("SeedStandardExpenseConditionRules partial: %v", err)
	}
	if partialSeed.CreatedCount != 2 || len(partialSeed.MissingExpenseTypes) != 11 {
		t.Fatalf("unexpected partial seed result: %+v", partialSeed)
	}

	// Verify no expense_types were auto-created
	allTypes, err := rt.Expenses.ListExpenseTypes(false)
	if err != nil {
		t.Fatalf("ListExpenseTypes: %v", err)
	}
	if len(allTypes) != 2 {
		t.Fatalf("expected SeedStandardExpenseConditionRules never to auto-create expense_types, got %d", len(allTypes))
	}

	// Create the remaining 11 standard expense types
	remainingNames := []string{
		"Transport Charges-LCL",
		"Warehouse Charges-LCL",
		"CFS Charges-FCL",
		"Clearing & Forwarding FCL",
		"Transport Charges-FCL",
		"Warehouse Charges-FCL",
		"Clearing&Forwarding-Air",
		"Transport Charges-Air",
		"Warehouse Charges-Air",
		"Freight & Transport - Import SEA",
		"Freight & Transport - Import Air",
	}
	for _, name := range remainingNames {
		if _, err := rt.Expenses.CreateExpenseType(models.ExpenseTypeInput{
			Name:              name,
			DefaultCGSTRateBP: 900,
			DefaultSGSTRateBP: 900,
			IsActive:          true,
		}); err != nil {
			t.Fatalf("CreateExpenseType %q: %v", name, err)
		}
	}

	fullPreview, err := rt.Expenses.PreviewStandardExpenseConditionRules()
	if err != nil {
		t.Fatalf("PreviewStandardExpenseConditionRules full: %v", err)
	}
	if len(fullPreview.AlreadyPresent) != 2 || len(fullPreview.ToCreate) != 18 || len(fullPreview.MissingExpenseTypes) != 0 {
		t.Fatalf("expected 2 present, 18 to create, 0 missing; got %+v", fullPreview)
	}

	fullSeed, err := rt.Expenses.SeedStandardExpenseConditionRules()
	if err != nil {
		t.Fatalf("SeedStandardExpenseConditionRules full: %v", err)
	}
	if fullSeed.CreatedCount != 18 || fullSeed.SkippedCount != 2 || len(fullSeed.MissingExpenseTypes) != 0 {
		t.Fatalf("unexpected full seed result: %+v", fullSeed)
	}

	// Idempotent on second call
	secondSeed, err := rt.Expenses.SeedStandardExpenseConditionRules()
	if err != nil {
		t.Fatalf("SeedStandardExpenseConditionRules second call: %v", err)
	}
	if secondSeed.CreatedCount != 0 || secondSeed.SkippedCount != 20 || len(secondSeed.MissingExpenseTypes) != 0 {
		t.Fatalf("expected idempotent second seed (0 created, 20 skipped), got %+v", secondSeed)
	}

	// Additive matching outcomes
	outcomes := []struct {
		cat        string
		incoterm   string
		wantCount  int
		wantExempt string
	}{
		{"LCL", "CIF", 4, ""},
		{"LCL", "EXW", 5, ""},
		{"LCL", "FOB", 5, ""},
		{"LCL", "FCA", 5, ""},
		{"FCL", "CIF", 4, ""},
		{"FCL", "EXW", 5, ""},
		{"FCL", "FOB", 5, ""},
		{"FCL", "FCA", 5, ""},
		{"AIR", "CIF", 3, ""},
		{"AIR", "EXW", 4, ""},
		{"AIR", "FOB", 4, ""},
		{"AIR", "FCA", 4, ""},
		{"LCL", "CFR", 4, ""},
		{"LCL", "DDP", 0, "DDP — no expenses expected"},
		{"AIR", "DAP", 0, "DAP — no expenses expected"},
	}
	for _, oc := range outcomes {
		got, err := rt.Expenses.PreviewExpenseConditions(oc.cat, oc.incoterm)
		if err != nil {
			t.Fatalf("PreviewExpenseConditions(%q, %q): %v", oc.cat, oc.incoterm, err)
		}
		if len(got.Items) != oc.wantCount {
			t.Errorf("PreviewExpenseConditions(%q, %q) item count = %d, want %d (items=%+v)", oc.cat, oc.incoterm, len(got.Items), oc.wantCount, got.Items)
		}
		if got.ExemptReason != oc.wantExempt {
			t.Errorf("PreviewExpenseConditions(%q, %q) exemptReason = %q, want %q", oc.cat, oc.incoterm, got.ExemptReason, oc.wantExempt)
		}
	}
}

func TestExpenseConditionChecklistStatusesWaiversAndCriteriaWarnings(t *testing.T) {
	rt := setupExpenseEnv(t)

	sup, err := rt.Suppliers.Create(models.SupplierInput{
		SupplierName: "Test Supplier",
		ShortName:    "TESTSUP",
		Country:      "Germany",
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}
	sp, err := rt.Expenses.CreateServiceProvider(models.ServiceProviderInput{
		Name:  "Manthra Shipping",
		GSTIN: "33ANGPK4730Q1ZP",
	})
	if err != nil {
		t.Fatalf("create service provider: %v", err)
	}

	var etLCL, etFreight models.ExpenseType
	for _, name := range []string{
		"Clearing & Forwarding LCL",
		"LCL Charges",
		"Transport Charges-LCL",
		"Warehouse Charges-LCL",
		"Freight & Transport - Import SEA",
	} {
		et, err := rt.Expenses.CreateExpenseType(models.ExpenseTypeInput{
			Name:              name,
			DefaultCGSTRateBP: 900,
			DefaultSGSTRateBP: 900,
			IsActive:          true,
		})
		if err != nil {
			t.Fatalf("create expense type %q: %v", name, err)
		}
		if name == "LCL Charges" {
			etLCL = et
		}
		if name == "Freight & Transport - Import SEA" {
			etFreight = et
		}
	}
	if _, err := rt.Expenses.SeedStandardExpenseConditionRules(); err != nil {
		t.Fatalf("SeedStandardExpenseConditionRules: %v", err)
	}

	// 1. Sea shipment with blank ShipmentType -> criteriaWarnings, no items
	seaBlank, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-SEA-BLANK",
		InvoiceDate:     "2026-05-01",
		GoodsCategory:   "Machinery",
		InvoiceValue:    1000,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		ShipmentMode:    "Sea",
		ShipmentType:    "",
	})
	if err != nil {
		t.Fatalf("create seaBlank shipment: %v", err)
	}
	seaBlankChecklist, err := rt.Expenses.GetShipmentExpenseChecklist(seaBlank.ID)
	if err != nil {
		t.Fatalf("GetShipmentExpenseChecklist seaBlank: %v", err)
	}
	if seaBlankChecklist.CargoCategory != "" || len(seaBlankChecklist.CriteriaWarnings) == 0 || seaBlankChecklist.IsComplete {
		t.Fatalf("expected criteria warning and IsComplete=false for Sea/'', got %+v", seaBlankChecklist)
	}

	// 2. Road shipment with blank ShipmentType -> no warning, * rules only (0 here)
	roadBlank, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-ROAD-BLANK",
		InvoiceDate:     "2026-05-01",
		GoodsCategory:   "Machinery",
		InvoiceValue:    1000,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		ShipmentMode:    "Road",
		ShipmentType:    "",
	})
	if err != nil {
		t.Fatalf("create roadBlank shipment: %v", err)
	}
	roadChecklist, err := rt.Expenses.GetShipmentExpenseChecklist(roadBlank.ID)
	if err != nil {
		t.Fatalf("GetShipmentExpenseChecklist roadBlank: %v", err)
	}
	if len(roadChecklist.CriteriaWarnings) != 0 || !roadChecklist.IsComplete {
		t.Fatalf("expected no criteria warning and IsComplete=true for Road/'', got %+v", roadChecklist)
	}

	// 3. LCL + EXW shipment -> 5 required items, test Recorded vs Missing vs Waived
	lclEXW, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-LCL-EXW",
		InvoiceDate:     "2026-05-02",
		GoodsCategory:   "Machinery",
		InvoiceValue:    1000,
		InvoiceCurrency: "USD",
		Incoterm:        "EXW",
		ShipmentMode:    "Sea",
		ShipmentType:    "LCL",
	})
	if err != nil {
		t.Fatalf("create lclEXW shipment: %v", err)
	}

	// Record 1 expense line for LCL Charges
	if _, err := rt.Expenses.CreateExpenseInvoice(models.ExpenseInvoiceRequest{
		ShipmentID:        lclEXW.ID,
		ServiceProviderID: sp.ID,
		InvoiceNo:         "EXP-LCL-1",
		InvoiceDate:       "2026-05-03",
		Currency:          "INR",
		Lines: []models.ExpenseLineInput{
			{ExpenseTypeID: etLCL.ID, AmountPaise: 100000, CGSTRateBP: 900, SGSTRateBP: 900},
		},
	}); err != nil {
		t.Fatalf("CreateExpenseInvoice: %v", err)
	}

	chk, err := rt.Expenses.GetShipmentExpenseChecklist(lclEXW.ID)
	if err != nil {
		t.Fatalf("GetShipmentExpenseChecklist lclEXW: %v", err)
	}
	if chk.RequiredMissing != 4 || chk.RecordedCount != 1 || chk.MissingCount != 4 || chk.IsComplete {
		t.Fatalf("expected 1 recorded / 4 missing, got %+v", chk)
	}
	var foundLCL bool
	for _, it := range chk.Items {
		if it.ExpenseTypeID == etLCL.ID {
			foundLCL = true
			if it.Status != "RECORDED" || it.RecordedInvoiceCount != 1 || it.RecordedAmountPaise != 118000 {
				t.Fatalf("unexpected RECORDED item: %+v", it)
			}
		}
	}
	if !foundLCL {
		t.Fatalf("LCL Charges item not found in checklist")
	}

	// Waive requires non-empty reason
	if _, err := rt.Expenses.WaiveShipmentExpense(lclEXW.ID, etFreight.ID, "   "); err == nil {
		t.Fatalf("expected empty waive reason to fail")
	}

	// Waive Freight & Transport - Import SEA
	chk, err = rt.Expenses.WaiveShipmentExpense(lclEXW.ID, etFreight.ID, "Supplier paid port-to-port")
	if err != nil {
		t.Fatalf("WaiveShipmentExpense: %v", err)
	}
	if chk.RequiredMissing != 3 || chk.WaivedCount != 1 {
		t.Fatalf("expected 3 required missing and 1 waived, got %+v", chk)
	}
	for _, it := range chk.Items {
		if it.ExpenseTypeID == etFreight.ID {
			if it.Status != "WAIVED" || it.WaiveReason != "Supplier paid port-to-port" {
				t.Fatalf("unexpected WAIVED item: %+v", it)
			}
		}
	}

	// Unwaive Freight
	chk, err = rt.Expenses.UnwaiveShipmentExpense(lclEXW.ID, etFreight.ID)
	if err != nil {
		t.Fatalf("UnwaiveShipmentExpense: %v", err)
	}
	if chk.RequiredMissing != 4 || chk.WaivedCount != 0 {
		t.Fatalf("expected 4 required missing and 0 waived after unwaive, got %+v", chk)
	}

	// Frozen shipment must refuse both Waive and Unwaive
	if _, err := rt.DB.DB().Exec(`UPDATE shipments SET is_frozen = 1 WHERE id = ?`, lclEXW.ID); err != nil {
		t.Fatalf("freeze shipment: %v", err)
	}
	if _, err := rt.Expenses.WaiveShipmentExpense(lclEXW.ID, etFreight.ID, "Late waiver"); err == nil {
		t.Fatalf("expected WaiveShipmentExpense on frozen shipment to fail")
	}
	if _, err := rt.Expenses.UnwaiveShipmentExpense(lclEXW.ID, etFreight.ID); err == nil {
		t.Fatalf("expected UnwaiveShipmentExpense on frozen shipment to fail")
	}
}

type countingConnector struct {
	drv   driver.Driver
	dsn   string
	count *atomic.Int64
}

func (c *countingConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.drv.Open(c.dsn)
	if err != nil {
		return nil, err
	}
	return &countingConn{Conn: conn, count: c.count}, nil
}

func (c *countingConnector) Driver() driver.Driver { return c.drv }

type countingConn struct {
	driver.Conn
	count *atomic.Int64
}

func (c *countingConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if ec, ok := c.Conn.(driver.ExecerContext); ok {
		return ec.ExecContext(ctx, query, args)
	}
	return nil, driver.ErrSkip
}

func (c *countingConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if bt, ok := c.Conn.(driver.ConnBeginTx); ok {
		return bt.BeginTx(ctx, opts)
	}
	return c.Conn.Begin() //nolint:staticcheck
}

func (c *countingConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.count.Add(1)
	if qc, ok := c.Conn.(driver.QueryerContext); ok {
		return qc.QueryContext(ctx, query, args)
	}
	return nil, driver.ErrSkip
}

func (c *countingConn) Prepare(query string) (driver.Stmt, error) {
	return c.Conn.Prepare(query)
}

func TestBuildChecklistsConstantQueryCount(t *testing.T) {
	rt := setupExpenseEnv(t)

	var queryCount atomic.Int64
	db := sql.OpenDB(&countingConnector{
		drv:   rt.DB.DB().Driver(),
		dsn:   filepath.Join(t.TempDir(), "counting.db") + "?_foreign_keys=on",
		count: &queryCount,
	})
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })

	if _, err := migrations.Run(context.Background(), db, "test", nil); err != nil {
		t.Fatalf("migrations.Run on counting DB: %v", err)
	}

	aud := audit.NewService(db)
	svc := expenses.NewService(db, rt.Security, aud, "")

	// Seed minimal supplier, expense types, rules, and 10 shipments directly in counting DB
	if _, err := db.Exec(`INSERT INTO suppliers (id, supplier_name, short_name, country, email, phone, is_active) VALUES ('SUP-1', 'Test', 'TST', 'DE', 'test@example.com', '0000000000', 1)`); err != nil {
		t.Fatalf("insert supplier: %v", err)
	}
	for _, name := range []string{"Clearing & Forwarding LCL", "LCL Charges", "Transport Charges-LCL", "Warehouse Charges-LCL", "Freight & Transport - Import SEA"} {
		if _, err := svc.CreateExpenseType(models.ExpenseTypeInput{
			Name: name, DefaultCGSTRateBP: 900, DefaultSGSTRateBP: 900, IsActive: true,
		}); err != nil {
			t.Fatalf("CreateExpenseType %q: %v", name, err)
		}
	}
	if _, err := svc.SeedStandardExpenseConditionRules(); err != nil {
		t.Fatalf("SeedStandardExpenseConditionRules: %v", err)
	}

	shipments := make([]models.Shipment, 0, 10)
	for i := 0; i < 10; i++ {
		id := fmt.Sprintf("SHP-BATCH-%02d", i)
		incoterm := "EXW"
		mode := "Sea"
		stype := "LCL"
		if i == 0 {
			incoterm = "DDP"
		} else if i == 1 {
			stype = ""
		}
		if _, err := db.Exec(`
			INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type)
			VALUES (?, 'SUP-1', ?, '2026-05-01', 'Parts', 100, 'USD', ?, ?, ?)`,
			id, fmt.Sprintf("INV-%02d", i), incoterm, mode, stype,
		); err != nil {
			t.Fatalf("insert shipment %d: %v", i, err)
		}
		shipments = append(shipments, models.Shipment{
			ID:           id,
			Incoterm:     incoterm,
			ShipmentMode: mode,
			ShipmentType: stype,
		})
	}

	queryCount.Store(0)
	res1, err := svc.BuildChecklists(shipments[:1])
	if err != nil {
		t.Fatalf("BuildChecklists(1): %v", err)
	}
	q1 := queryCount.Load()
	if len(res1) != 1 {
		t.Fatalf("expected 1 checklist, got %d", len(res1))
	}
	if q1 != 3 {
		t.Fatalf("BuildChecklists(1) executed %d queries, want 3", q1)
	}

	queryCount.Store(0)
	res10, err := svc.BuildChecklists(shipments)
	if err != nil {
		t.Fatalf("BuildChecklists(10): %v", err)
	}
	q10 := queryCount.Load()
	if len(res10) != 10 {
		t.Fatalf("expected 10 checklists, got %d", len(res10))
	}
	if q10 != 3 {
		t.Fatalf("BuildChecklists(10) executed %d queries, want 3 (constant regardless of slice length)", q10)
	}
	if res10["SHP-BATCH-00"].ExemptReason != "DDP — no expenses expected" {
		t.Fatalf("expected DDP exempt reason, got %+v", res10["SHP-BATCH-00"])
	}
	if len(res10["SHP-BATCH-01"].CriteriaWarnings) == 0 {
		t.Fatalf("expected Sea/'' criteria warning, got %+v", res10["SHP-BATCH-01"])
	}
	if res10["SHP-BATCH-02"].RequiredMissing != 5 {
		t.Fatalf("expected 5 missing required items for LCL+EXW, got %+v", res10["SHP-BATCH-02"])
	}
}
