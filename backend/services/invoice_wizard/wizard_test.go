package invoice_wizard_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/invoice"
	"github.com/janayuv/import-manager-next/backend/services/invoice_wizard"
	"github.com/janayuv/import-manager-next/backend/services/item_master"
	"github.com/janayuv/import-manager-next/backend/services/security"
	"github.com/janayuv/import-manager-next/backend/services/shipment"
	"github.com/janayuv/import-manager-next/backend/services/supplier"
)

func TestInvoiceWizardDraftFinalizePasteAndTransition(t *testing.T) {
	tmp := t.TempDir()
	mgr, err := connection.OpenEncrypted(filepath.Join(tmp, "wiz_test.db"), "test-key-32-chars-minimum-123456")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = mgr.Close() }()
	db := mgr.DB()

	if _, err := migrations.Run(context.Background(), db, "1.0.0", nil); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	auditSvc := audit.NewService(db)
	secSvc := security.NewService(db, false, auditSvc)
	if _, err := secSvc.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("setup admin: %v", err)
	}

	supSvc := supplier.NewService(db, secSvc, auditSvc)
	sup, _ := supSvc.Create(models.SupplierInput{SupplierName: "Orion GmbH", Country: "Germany", IsActive: true})

	itemSvc := item_master.NewService(db, secSvc, auditSvc, tmp)
	it, _ := itemSvc.Create(models.ItemInput{
		PartNumber: "OR-100", ItemDescription: "Stepper Motor", Unit: "PCS", Currency: "USD",
		UnitPrice: 100.00, HSNCode: "85011090", SupplierID: sup.ID, IsActive: true, BCD: "7.5", SWS: "10", IGST: "18",
	})

	shipSvc := shipment.NewService(db, secSvc, auditSvc)
	sh, _ := shipSvc.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "CI-900", InvoiceDate: "2026-11-10",
		GoodsCategory: "Motors", InvoiceValue: 500.00, InvoiceCurrency: "USD", Incoterm: "CIF",
	})

	wiz := invoice_wizard.NewService(db, secSvc, auditSvc)
	invSvc := invoice.NewService(db, secSvc, auditSvc)

	// Multi-line paste format A (tab delimited with diverged price 105 vs master 100)
	parsed, err := wiz.ParseMultiLinePaste("OR-100\t4\t105.00\nUNKNOWN-PN\t2\t50")
	if err != nil || len(parsed) != 2 {
		t.Fatalf("paste parse failed: %+v err=%v", parsed, err)
	}
	if !parsed[0].Matched || !parsed[0].PriceDiverged || parsed[1].Matched {
		t.Fatalf("unexpected paste match/divergence flags: %+v", parsed)
	}

	// Finalize MUST fail when sum (4 * 100 = 400) != shipment.invoice_value (500)
	if _, err := wiz.SaveInvoice(models.SaveInvoiceRequest{
		ShipmentID: sh.ID, Finalize: true, LineTotalDecimals: 2, InvoiceTotalDecimals: 2,
		Lines: []models.InvoiceLineInput{{ItemID: it.ID, Quantity: 4, UnitPrice: 100}},
	}); err == nil {
		t.Fatalf("expected finalize mismatch error")
	}

	// Draft bypasses total mismatch and transitions shipment -> in-transit
	draft, err := wiz.SaveInvoice(models.SaveInvoiceRequest{
		ShipmentID: sh.ID, Finalize: false, LineTotalDecimals: 2, InvoiceTotalDecimals: 2,
		Lines: []models.InvoiceLineInput{{ItemID: it.ID, Quantity: 4, UnitPrice: 100}},
	})
	if err != nil {
		t.Fatalf("draft save failed: %v", err)
	}
	if draft.Invoice.Status != "Draft" || draft.Invoice.ComputedTotal != 400.00 {
		t.Fatalf("unexpected draft: %+v", draft)
	}
	shMid, _ := shipSvc.GetByID(sh.ID)
	if shMid.Status != "in-transit" {
		t.Fatalf("expected shipment auto-transitioned to in-transit, got %s", shMid.Status)
	}

	// Active shipments includes sh while invoice is Draft
	activeBefore, err := invSvc.ListActiveShipmentsForInvoicing()
	if err != nil || len(activeBefore) != 1 || activeBefore[0].ID != sh.ID {
		t.Fatalf("expected 1 active shipment before finalize, got %+v err=%v", activeBefore, err)
	}

	// Finalize with exact match (5 * 100 = 500) + freeze shipment succeeds
	final, err := wiz.SaveInvoice(models.SaveInvoiceRequest{
		InvoiceID: draft.Invoice.ID, ShipmentID: sh.ID, Finalize: true, FreezeShipment: true,
		LineTotalDecimals: 2, InvoiceTotalDecimals: 2,
		Lines: []models.InvoiceLineInput{{ItemID: it.ID, Quantity: 5, UnitPrice: 100, DutyPercent: 7.5, SWSPercent: 10, IGSTPercent: 18}},
	})
	if err != nil {
		t.Fatalf("finalize failed: %v", err)
	}
	if final.Invoice.Status != "Finalized" || !final.Invoice.ShipmentFrozen {
		t.Fatalf("expected Finalized + Frozen, got %+v", final.Invoice)
	}

	// Once invoice is Finalized, shipment is no longer eligible and excluded from ListActiveShipmentsForInvoicing
	activeAfter, err := invSvc.ListActiveShipmentsForInvoicing()
	if err != nil {
		t.Fatalf("list active shipments after finalize failed: %v", err)
	}
	if len(activeAfter) != 0 {
		t.Fatalf("expected 0 active shipments after finalize, got %d", len(activeAfter))
	}
	// Delete blocked on frozen shipment
	if err := invSvc.Delete(final.Invoice.ID); err == nil {
		t.Fatalf("expected delete blocked on frozen shipment")
	}
}

func TestInvoiceWizardContainerAssignmentAndValidation(t *testing.T) {
	tmp := t.TempDir()
	mgr, err := connection.OpenEncrypted(filepath.Join(tmp, "wiz_container_test.db"), "test-key-32-chars-minimum-123456")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = mgr.Close() }()
	db := mgr.DB()

	if _, err := migrations.Run(context.Background(), db, "1.0.0", nil); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	auditSvc := audit.NewService(db)
	secSvc := security.NewService(db, false, auditSvc)
	if _, err := secSvc.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("setup admin: %v", err)
	}

	supSvc := supplier.NewService(db, secSvc, auditSvc)
	sup, err := supSvc.Create(models.SupplierInput{SupplierName: "Orion GmbH", Country: "Germany", IsActive: true})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}

	itemSvc := item_master.NewService(db, secSvc, auditSvc, tmp)
	it, err := itemSvc.Create(models.ItemInput{
		PartNumber: "OR-100", ItemDescription: "Stepper Motor", Unit: "PCS", Currency: "USD",
		UnitPrice: 100.00, HSNCode: "85011090", SupplierID: sup.ID, IsActive: true, BCD: "7.5", SWS: "10", IGST: "18",
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}

	shipSvc := shipment.NewService(db, secSvc, auditSvc)
	sh1, err := shipSvc.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "CI-901", InvoiceDate: "2026-11-10",
		GoodsCategory: "Motors", InvoiceValue: 1500.00, InvoiceCurrency: "USD", Incoterm: "CIF",
	})
	if err != nil {
		t.Fatalf("create sh1: %v", err)
	}
	contA, err := shipSvc.CreateContainer(models.ShipmentContainerInput{
		ShipmentID: sh1.ID, ContainerNumber: "CONT-A", ContainerSizeType: "40FT",
	})
	if err != nil {
		t.Fatalf("create CONT-A: %v", err)
	}
	contB, err := shipSvc.CreateContainer(models.ShipmentContainerInput{
		ShipmentID: sh1.ID, ContainerNumber: "CONT-B", ContainerSizeType: "20FT",
	})
	if err != nil {
		t.Fatalf("create CONT-B: %v", err)
	}

	sh2, err := shipSvc.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "CI-902", InvoiceDate: "2026-11-11",
		GoodsCategory: "Motors", InvoiceValue: 500.00, InvoiceCurrency: "USD", Incoterm: "CIF",
	})
	if err != nil {
		t.Fatalf("create sh2: %v", err)
	}
	contOther, err := shipSvc.CreateContainer(models.ShipmentContainerInput{
		ShipmentID: sh2.ID, ContainerNumber: "CONT-OTHER", ContainerSizeType: "40FT",
	})
	if err != nil {
		t.Fatalf("create CONT-OTHER: %v", err)
	}

	wiz := invoice_wizard.NewService(db, secSvc, auditSvc)
	invSvc := invoice.NewService(db, secSvc, auditSvc)

	// Save Draft invoice on sh1 with 2 lines for the same itemID in different containers.
	draft, err := wiz.SaveInvoice(models.SaveInvoiceRequest{
		ShipmentID: sh1.ID, Finalize: false, LineTotalDecimals: 2, InvoiceTotalDecimals: 2,
		Lines: []models.InvoiceLineInput{
			{ItemID: it.ID, ContainerID: contA.ID, Quantity: 10, UnitPrice: 100},
			{ItemID: it.ID, ContainerID: contB.ID, Quantity: 5, UnitPrice: 100},
		},
	})
	if err != nil {
		t.Fatalf("save draft with containers failed: %v", err)
	}

	detail, err := invSvc.GetDetail(draft.Invoice.ID)
	if err != nil {
		t.Fatalf("GetDetail failed: %v", err)
	}
	if len(detail.Lines) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(detail.Lines))
	}
	findByQty := func(lines []models.InvoiceLineItem, qty float64) (models.InvoiceLineItem, bool) {
		for _, ln := range lines {
			if ln.Quantity == qty {
				return ln, true
			}
		}
		return models.InvoiceLineItem{}, false
	}
	ln1, ok := findByQty(detail.Lines, 10)
	if !ok || ln1.ContainerID != contA.ID || ln1.ContainerNumber != "CONT-A" || ln1.ContainerSizeType != "40FT" {
		t.Fatalf("expected line qty=10 hydrated with CONT-A 40FT, got %+v", ln1)
	}
	ln2, ok := findByQty(detail.Lines, 5)
	if !ok || ln2.ContainerID != contB.ID || ln2.ContainerNumber != "CONT-B" || ln2.ContainerSizeType != "20FT" {
		t.Fatalf("expected line qty=5 hydrated with CONT-B 20FT, got %+v", ln2)
	}

	// Re-save as Finalized preserving both ContainerIDs.
	finalized, err := wiz.SaveInvoice(models.SaveInvoiceRequest{
		InvoiceID: draft.Invoice.ID, ShipmentID: sh1.ID, Finalize: true, FreezeShipment: false,
		LineTotalDecimals: 2, InvoiceTotalDecimals: 2,
		Lines: []models.InvoiceLineInput{
			{ItemID: it.ID, ContainerID: contA.ID, Quantity: 10, UnitPrice: 100},
			{ItemID: it.ID, ContainerID: contB.ID, Quantity: 5, UnitPrice: 100},
		},
	})
	if err != nil {
		t.Fatalf("finalize with containers failed: %v", err)
	}
	if finalized.Invoice.Status != "Finalized" {
		t.Fatalf("expected Finalized status, got %s", finalized.Invoice.Status)
	}
	ln1F, ok1 := findByQty(finalized.Lines, 10)
	ln2F, ok2 := findByQty(finalized.Lines, 5)
	if !ok1 || !ok2 || ln1F.ContainerID != contA.ID || ln2F.ContainerID != contB.ID {
		t.Fatalf("expected both ContainerIDs to survive Finalized save, got %+v", finalized.Lines)
	}

	// Re-save Line 1 with ContainerID="" and assert Line 1 becomes unassigned while Line 2 keeps CONT-B.
	unassigned, err := wiz.SaveInvoice(models.SaveInvoiceRequest{
		InvoiceID: draft.Invoice.ID, ShipmentID: sh1.ID, Finalize: true, FreezeShipment: false,
		LineTotalDecimals: 2, InvoiceTotalDecimals: 2,
		Lines: []models.InvoiceLineInput{
			{ItemID: it.ID, ContainerID: "", Quantity: 10, UnitPrice: 100},
			{ItemID: it.ID, ContainerID: contB.ID, Quantity: 5, UnitPrice: 100},
		},
	})
	if err != nil {
		t.Fatalf("re-save unassigning line 1 failed: %v", err)
	}
	ln1U, ok1 := findByQty(unassigned.Lines, 10)
	ln2U, ok2 := findByQty(unassigned.Lines, 5)
	if !ok1 || !ok2 {
		t.Fatalf("missing lines after unassign: %+v", unassigned.Lines)
	}
	if ln1U.ContainerID != "" || ln1U.ContainerNumber != "" || ln1U.ContainerSizeType != "" {
		t.Fatalf("expected line 1 unassigned, got %+v", ln1U)
	}
	if ln2U.ContainerID != contB.ID || ln2U.ContainerNumber != "CONT-B" || ln2U.ContainerSizeType != "20FT" {
		t.Fatalf("expected line 2 to keep CONT-B, got %+v", ln2U)
	}

	// Attempt SaveInvoice on sh1 with CONT-OTHER.ID (from sh2) -> expect error ("does not belong to shipment").
	if _, err := wiz.SaveInvoice(models.SaveInvoiceRequest{
		InvoiceID: draft.Invoice.ID, ShipmentID: sh1.ID, Finalize: false,
		LineTotalDecimals: 2, InvoiceTotalDecimals: 2,
		Lines: []models.InvoiceLineInput{
			{ItemID: it.ID, ContainerID: contOther.ID, Quantity: 10, UnitPrice: 100},
		},
	}); err == nil || !strings.Contains(err.Error(), "does not belong to shipment") {
		t.Fatalf("expected error containing 'does not belong to shipment', got: %v", err)
	}

	// Soft-delete CONT-B and attempt SaveInvoice referencing CONT-B.ID -> expect validation error.
	if err := shipSvc.DeleteContainer(contB.ID); err != nil {
		t.Fatalf("DeleteContainer failed: %v", err)
	}
	if _, err := wiz.SaveInvoice(models.SaveInvoiceRequest{
		InvoiceID: draft.Invoice.ID, ShipmentID: sh1.ID, Finalize: false,
		LineTotalDecimals: 2, InvoiceTotalDecimals: 2,
		Lines: []models.InvoiceLineInput{
			{ItemID: it.ID, ContainerID: contB.ID, Quantity: 5, UnitPrice: 100},
		},
	}); err == nil {
		t.Fatalf("expected validation error referencing soft-deleted container %s", contB.ID)
	}
}
