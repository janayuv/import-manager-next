package payment_po_test

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/payment_po"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

func setupTestService(t *testing.T) (*payment_po.Service, *connection.Manager) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test_erp.db")
	mgr, err := connection.OpenEncrypted(dbPath, "test-key-po-01")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	_, err = migrations.Run(context.Background(), mgr.DB(), "1.0.0", nil)
	if err != nil {
		mgr.Close()
		t.Fatalf("run migrations: %v", err)
	}

	auditSvc := audit.NewService(mgr.DB())
	secSvc := security.NewService(mgr.DB(), false, auditSvc)
	if _, err := secSvc.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		mgr.Close()
		t.Fatalf("admin setup: %v", err)
	}

	svc := payment_po.NewService(mgr.DB(), secSvc, auditSvc)
	return svc, mgr
}

func TestPurchaseOrderCreationAndStagedMilestones(t *testing.T) {
	svc, mgr := setupTestService(t)
	defer mgr.Close()

	var supID string
	err := mgr.DB().QueryRow(`SELECT id FROM suppliers LIMIT 1`).Scan(&supID)
	if err != nil {
		t.Fatalf("query supplier: %v", err)
	}

	// 1. Create a PO with 40-40-20 terms
	poInput := models.PurchaseOrderInput{
		PONumber:           "PO-2026-TEST-001",
		PODate:             "2026-11-20",
		SupplierID:         supID,
		Currency:           "USD",
		ExchangeRate:       85.50,
		Incoterm:           "FOB",
		PaymentTermsPreset: "40_40_20",
		PaymentTermsDesc:   "40% Advance, 40% on BL, 20% on Delivery",
		LineItems: []models.POLineItemInput{
			{
				PartNumber:      "COMP-X100",
				ItemDescription: "Industrial Microcontroller Unit",
				Quantity:        100,
				Unit:            "NOS",
				UnitPrice:       50.0,
			},
		},
	}

	po, err := svc.CreatePurchaseOrder(poInput)
	if err != nil {
		t.Fatalf("create purchase order: %v", err)
	}

	if po.TotalAmount != 5000.0 {
		t.Fatalf("expected total amount 5000.0, got %.2f", po.TotalAmount)
	}
	if len(po.Milestones) != 3 {
		t.Fatalf("expected 3 milestones for 40_40_20, got %d", len(po.Milestones))
	}
	if po.Milestones[0].Percentage != 40.0 || po.Milestones[0].Amount != 2000.0 {
		t.Fatalf("expected milestone 1 to be 40%% ($2000), got %.1f%% ($%.2f)", po.Milestones[0].Percentage, po.Milestones[0].Amount)
	}
	if po.Milestones[1].Percentage != 40.0 || po.Milestones[1].Amount != 2000.0 {
		t.Fatalf("expected milestone 2 to be 40%% ($2000), got %.1f%% ($%.2f)", po.Milestones[1].Percentage, po.Milestones[1].Amount)
	}
	if po.Milestones[2].Percentage != 20.0 || po.Milestones[2].Amount != 1000.0 {
		t.Fatalf("expected milestone 3 to be 20%% ($1000), got %.1f%% ($%.2f)", po.Milestones[2].Percentage, po.Milestones[2].Amount)
	}

	// 2. Process Advance Payment for Milestone 1 ($2,000)
	ms1 := po.Milestones[0]
	payInput := models.PaymentInput{
		PaymentDate:     "2026-11-20",
		SupplierID:      po.SupplierID,
		PaymentType:     "PO_ADVANCE",
		PaymentMode:     "WIRE_TRANSFER",
		Currency:        "USD",
		ExchangeRate:    85.50,
		TotalAmount:     2000.0,
		BankName:        "Citibank NA",
		BankAccountNo:   "ACC-987654321",
		ReferenceNumber: "UTR-CITI-20261120-001",
		Allocations: []models.PaymentAllocationInput{
			{
				POID:          po.ID,
				POMilestoneID: ms1.ID,
				GrossAmount:   2000.0,
				Notes:         "40% Advance on order confirmation",
			},
		},
	}

	pay, err := svc.CreatePayment(payInput)
	if err != nil {
		t.Fatalf("create payment: %v", err)
	}
	if pay.TotalAmount != 2000.0 {
		t.Fatalf("expected payment total 2000.0, got %.2f", pay.TotalAmount)
	}

	// 3. Verify PO updated balances
	poUpdated, err := svc.GetPurchaseOrder(po.ID)
	if err != nil {
		t.Fatalf("get po: %v", err)
	}
	if poUpdated.AdvancePaid != 2000.0 {
		t.Fatalf("expected advance paid 2000.0, got %.2f", poUpdated.AdvancePaid)
	}
	if poUpdated.AdvanceBalance != 0.0 {
		t.Fatalf("expected advance balance 0.0, got %.2f", poUpdated.AdvanceBalance)
	}
	if poUpdated.TotalBalance != 3000.0 {
		t.Fatalf("expected total balance 3000.0, got %.2f", poUpdated.TotalBalance)
	}

	// 4. Test Material Tracking:
	// Total ordered: 100 nos. Advance % = 40% (2000/5000).
	// Advance-covered quantity = 40 nos.
	matItems, summary, err := svc.GetMaterialTracking(po.SupplierID, "")
	if err != nil {
		t.Fatalf("get material tracking: %v", err)
	}
	if len(matItems) == 0 {
		t.Fatalf("expected tracked material items")
	}
	item := matItems[0]
	if item.OrderedQuantity != 100.0 {
		t.Fatalf("expected ordered qty 100, got %.2f", item.OrderedQuantity)
	}
	if item.AdvancePaidQuantity != 40.0 {
		t.Fatalf("expected advance-paid qty 40.0, got %.2f", item.AdvancePaidQuantity)
	}
	if item.AdvanceLockedCapital != 2000.0 { // 40 nos * $50
		t.Fatalf("expected locked capital $2000.0, got %.2f", item.AdvanceLockedCapital)
	}
	if summary.TotalAdvanceCapitalLocked != 2000.0 {
		t.Fatalf("expected total locked capital $2000.0, got %.2f", summary.TotalAdvanceCapitalLocked)
	}

	// 5. Record partial receipt of 30 nos
	err = svc.RecordMaterialReceipt(models.MaterialReceiptInput{
		POLineItemID:     item.POLineItemID,
		ReceiptDate:      "2026-11-22",
		QuantityReceived: 30.0,
		Remarks:          "Batch 1 shipment received (30 units)",
	})
	if err != nil {
		t.Fatalf("record material receipt: %v", err)
	}

	matItemsAfter, _, err := svc.GetMaterialTracking(po.SupplierID, "")
	if err != nil {
		t.Fatalf("get material tracking after receipt: %v", err)
	}
	itemAfter := matItemsAfter[0]
	if itemAfter.ReceivedQuantity != 30.0 {
		t.Fatalf("expected received qty 30.0, got %.2f", itemAfter.ReceivedQuantity)
	}
	if itemAfter.PendingQuantity != 70.0 {
		t.Fatalf("expected pending qty 70.0, got %.2f", itemAfter.PendingQuantity)
	}
	if itemAfter.AdvancePaidPendingQuantity != 10.0 { // 40 paid - 30 received = 10 paid still not received
		t.Fatalf("expected advance-paid pending qty 10.0, got %.2f", itemAfter.AdvancePaidPendingQuantity)
	}
	if itemAfter.AdvanceLockedCapital != 500.0 { // 10 nos * $50 = $500
		t.Fatalf("expected locked capital $500.0, got %.2f", itemAfter.AdvanceLockedCapital)
	}

	// 6. Test Advance vs Invoice Reconciliation
	recon, err := svc.GetAdvanceReconciliation(po.SupplierID)
	if err != nil {
		t.Fatalf("get advance reconciliation: %v", err)
	}
	if len(recon) == 0 {
		t.Fatalf("expected reconciliation records")
	}
	r0 := recon[0]
	if r0.AdvancePaidAmount != 2000.0 {
		t.Fatalf("expected advance paid $2000, got %.2f", r0.AdvancePaidAmount)
	}
	if r0.VarianceType != "AWAITING_INVOICE" {
		t.Fatalf("expected awaiting invoice variance, got %s", r0.VarianceType)
	}

	// 7. Test Payment Annexure Generation
	annexure, err := svc.GeneratePaymentAnnexure(pay.ID, "Acme Imports Corp")
	if err != nil {
		t.Fatalf("generate payment annexure: %v", err)
	}
	if annexure.TotalNetAmount != 2000.0 {
		t.Fatalf("expected annexure net amount 2000.0, got %.2f", annexure.TotalNetAmount)
	}
	if len(annexure.Items) != 1 {
		t.Fatalf("expected 1 annexure item, got %d", len(annexure.Items))
	}
	if annexure.RemitterBank != "Citibank NA" {
		t.Fatalf("expected remitter bank Citibank NA, got %s", annexure.RemitterBank)
	}
	if annexure.NetAmountInWords == "" {
		t.Fatalf("expected net amount in words to be populated")
	}
}


func TestMultiInvoicePaymentAndAdvanceReconciliation(t *testing.T) {
	svc, mgr := setupTestService(t)
	defer mgr.Close()

	var supID string
	err := mgr.DB().QueryRow(`SELECT id FROM suppliers LIMIT 1`).Scan(&supID)
	if err != nil {
		t.Fatalf("query supplier: %v", err)
	}

	// 1. Create a PO with 100% advance
	po, err := svc.CreatePurchaseOrder(models.PurchaseOrderInput{
		PONumber:           "PO-100-ADV-001",
		PODate:             "2026-11-20",
		SupplierID:         supID,
		Currency:           "USD",
		PaymentTermsPreset: "100_ADVANCE",
		LineItems: []models.POLineItemInput{
			{
				PartNumber:      "P-100",
				ItemDescription: "Standard Parts",
				Quantity:        200,
				Unit:            "NOS",
				UnitPrice:       25.0,
			},
		},
	})
	if err != nil {
		t.Fatalf("create 100%% advance po: %v", err)
	}

	// 2. Pay 100% advance ($5000)
	pay, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate:     "2026-11-20",
		SupplierID:      supID,
		PaymentType:     "PO_ADVANCE",
		PaymentMode:     "TT",
		Currency:        "USD",
		TotalAmount:     5000.0,
		BankName:        "HSBC",
		ReferenceNumber: "HSBC-ADV-001",
		Allocations: []models.PaymentAllocationInput{
			{
				POID:          po.ID,
				POMilestoneID: po.Milestones[0].ID,
				GrossAmount:   5000.0,
				Notes:         "Full 100% advance",
			},
		},
	})
	if err != nil {
		t.Fatalf("create payment: %v", err)
	}
	if pay.TotalAmount != 5000.0 {
		t.Fatalf("expected pay total 5000, got %.2f", pay.TotalAmount)
	}

	// 3. Insert a shipment and invoice for this supplier
	shipmentID := "ship-test-recon-01"
	invoiceID := "inv-test-recon-01"
	_, err = mgr.DB().Exec(`
		INSERT INTO shipments (
			id, supplier_id, invoice_number, invoice_date, goods_category,
			invoice_value, invoice_currency, incoterm, po_id, is_frozen
		) VALUES (?, ?, 'INV-COMM-4800', '2026-11-25', 'General', 4800.0, 'USD', 'FOB', ?, 0)`,
		shipmentID, supID, po.ID)
	if err != nil {
		t.Fatalf("insert test shipment: %v", err)
	}

	_, err = mgr.DB().Exec(`
		INSERT INTO invoices (
			id, shipment_id, status, po_id, line_total_decimals, invoice_total_decimals
		) VALUES (?, ?, 'FINALIZED', ?, 2, 2)`,
		invoiceID, shipmentID, po.ID)
	if err != nil {
		t.Fatalf("insert test invoice: %v", err)
	}

	// 4. Test Advance Reconciliation:
	// Advance Paid = $5,000, Invoice Amount = $4,800.
	// Expected Variance: +$200 (Under-invoiced / Excess Advance of $200 held by supplier)
	recon, err := svc.GetAdvanceReconciliation(supID)
	if err != nil {
		t.Fatalf("get advance reconciliation: %v", err)
	}
	if len(recon) == 0 {
		t.Fatalf("expected reconciliation entries")
	}

	var found *models.AdvanceReconciliationSummary
	for i := range recon {
		if recon[i].POID == po.ID {
			found = &recon[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("expected reconciliation entry for po %s", po.ID)
	}

	if found.AdvancePaidAmount != 5000.0 {
		t.Fatalf("expected advance paid 5000, got %.2f", found.AdvancePaidAmount)
	}
	if found.TotalInvoicedAmount != 4800.0 {
		t.Fatalf("expected invoiced amount 4800, got %.2f", found.TotalInvoicedAmount)
	}
	if found.VarianceAmount != 200.0 {
		t.Fatalf("expected variance +200.0, got %.2f", found.VarianceAmount)
	}
	if found.VarianceType != "UNDER_INVOICED" {
		t.Fatalf("expected variance type UNDER_INVOICED, got %s", found.VarianceType)
	}
}

func seedTestInvoiceAndShipment(t *testing.T, mgr *connection.Manager, shipID, invID, supID, invNum, invDate, cur string, val float64, poID string) {
	t.Helper()
	var poVal any
	if poID != "" {
		poVal = poID
	}
	_, err := mgr.DB().Exec(`
		INSERT INTO shipments (
			id, supplier_id, invoice_number, invoice_date, goods_category,
			invoice_value, invoice_currency, incoterm, po_id, is_frozen
		) VALUES (?, ?, ?, ?, 'Parts', ?, ?, 'FOB', ?, 0)`,
		shipID, supID, invNum, invDate, val, cur, poVal)
	if err != nil {
		t.Fatalf("insert test shipment %s: %v", shipID, err)
	}
	_, err = mgr.DB().Exec(`
		INSERT INTO invoices (
			id, shipment_id, status, po_id, line_total_decimals, invoice_total_decimals
		) VALUES (?, ?, 'FINALIZED', ?, 2, 2)`,
		invID, shipID, poVal)
	if err != nil {
		t.Fatalf("insert test invoice %s: %v", invID, err)
	}
}

func TestListPurchaseOrdersLoadsMilestonesAndComputesPaidFromAllocations(t *testing.T) {
	svc, mgr := setupTestService(t)
	defer mgr.Close()

	var supID string
	if err := mgr.DB().QueryRow(`SELECT id FROM suppliers LIMIT 1`).Scan(&supID); err != nil {
		t.Fatalf("query supplier: %v", err)
	}

	po, err := svc.CreatePurchaseOrder(models.PurchaseOrderInput{
		PONumber:           "PO-LIST-MS-001",
		PODate:             "2026-11-20",
		SupplierID:         supID,
		Currency:           "USD",
		ExchangeRate:       85.0,
		Incoterm:           "FOB",
		PaymentTermsPreset: "40_40_20",
		LineItems: []models.POLineItemInput{
			{PartNumber: "P-MS-1", ItemDescription: "Part 1", Quantity: 100, Unit: "NOS", UnitPrice: 100.0},
		},
	})
	if err != nil {
		t.Fatalf("create PO: %v", err)
	}

	page, err := svc.ListPurchaseOrders(models.PurchaseOrderPageRequest{SupplierID: supID, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("list POs: %v", err)
	}
	if len(page.Items) == 0 || len(page.Items[0].Milestones) != 3 {
		t.Fatalf("expected ListPurchaseOrders to load 3 milestones, got %+v", page.Items)
	}

	// Pay $4,000 advance with empty POMilestoneID (should auto-resolve to M1)
	_, err = svc.CreatePayment(models.PaymentInput{
		PaymentDate:     "2026-11-21",
		SupplierID:      supID,
		PaymentType:     "PO_ADVANCE",
		PaymentMode:     "TT",
		Currency:        "USD",
		ExchangeRate:    85.0,
		TotalAmount:     4000.0,
		ReferenceNumber: "UTR-MS-AUTO-1",
		Allocations: []models.PaymentAllocationInput{
			{POID: po.ID, GrossAmount: 4000.0},
		},
	})
	if err != nil {
		t.Fatalf("create PO_ADVANCE with empty milestoneId: %v", err)
	}

	// Verify ListPurchaseOrders reflects AdvancePaid=4000 and M1 status=PAID
	pageAfter, err := svc.ListPurchaseOrders(models.PurchaseOrderPageRequest{SupplierID: supID, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("list POs after payment: %v", err)
	}
	if pageAfter.Items[0].AdvancePaid != 4000.0 {
		t.Fatalf("expected AdvancePaid=4000, got %.2f", pageAfter.Items[0].AdvancePaid)
	}
	if pageAfter.Items[0].Milestones[0].Status != "PAID" || pageAfter.Items[0].Milestones[0].BalanceAmount != 0 {
		t.Fatalf("expected milestone 1 PAID with 0 balance, got %+v", pageAfter.Items[0].Milestones[0])
	}

	// Attempting to pay another $4,000 on M1 must fail
	_, err = svc.CreatePayment(models.PaymentInput{
		PaymentDate:     "2026-11-22",
		SupplierID:      supID,
		PaymentType:     "PO_ADVANCE",
		PaymentMode:     "TT",
		Currency:        "USD",
		ExchangeRate:    85.0,
		TotalAmount:     4000.0,
		ReferenceNumber: "UTR-MS-DUP-1",
		Allocations: []models.PaymentAllocationInput{
			{POID: po.ID, POMilestoneID: po.Milestones[0].ID, GrossAmount: 4000.0},
		},
	})
	if err == nil {
		t.Fatalf("expected duplicate payment against already-paid milestone M1 to fail")
	}
}

func TestPreventDoublePaymentAcrossMilestonesAndInvoices(t *testing.T) {
	svc, mgr := setupTestService(t)
	defer mgr.Close()

	var supID string
	if err := mgr.DB().QueryRow(`SELECT id FROM suppliers LIMIT 1`).Scan(&supID); err != nil {
		t.Fatalf("query supplier: %v", err)
	}

	po, err := svc.CreatePurchaseOrder(models.PurchaseOrderInput{
		PONumber:           "PO-DBL-001",
		PODate:             "2026-11-10",
		SupplierID:         supID,
		Currency:           "USD",
		ExchangeRate:       85.0,
		Incoterm:           "FOB",
		PaymentTermsPreset: "40_40_20",
		LineItems: []models.POLineItemInput{
			{PartNumber: "P-DBL", ItemDescription: "Assembly", Quantity: 100, Unit: "NOS", UnitPrice: 100.0},
		},
	})
	if err != nil {
		t.Fatalf("create PO: %v", err)
	}

	// Pay M1 (40% = $4,000) and M2 (40% = $4,000) = $8,000 total PO pre-payments
	for i, ms := range po.Milestones[:2] {
		_, err = svc.CreatePayment(models.PaymentInput{
			PaymentDate:     "2026-11-12",
			SupplierID:      supID,
			PaymentType:     "PO_ADVANCE",
			PaymentMode:     "TT",
			Currency:        "USD",
			ExchangeRate:    85.0,
			TotalAmount:     ms.Amount,
			ReferenceNumber: "UTR-DBL-" + string(rune('A'+i)),
			Allocations: []models.PaymentAllocationInput{
				{POID: po.ID, POMilestoneID: ms.ID, GrossAmount: ms.Amount},
			},
		})
		if err != nil {
			t.Fatalf("pay milestone %d: %v", i+1, err)
		}
	}

	seedTestInvoiceAndShipment(t, mgr, "ship-dbl-1", "inv-dbl-1", supID, "INV-DBL-10000", "2026-11-20", "USD", 10000.0, po.ID)

	cands, err := svc.ListInvoicePaymentCandidates(supID)
	if err != nil {
		t.Fatalf("list candidates: %v", err)
	}
	if len(cands) != 1 || cands[0].AvailablePOAdvance != 8000.0 {
		t.Fatalf("expected AvailablePOAdvance=8000.0 across M1+M2, got %+v", cands)
	}

	// Paying $10,000 cash without advance adjustment would exceed PO total $10,000 -> MUST FAIL
	_, err = svc.CreatePayment(models.PaymentInput{
		PaymentDate:     "2026-11-21",
		SupplierID:      supID,
		PaymentType:     "SINGLE_INVOICE",
		PaymentMode:     "TT",
		Currency:        "USD",
		ExchangeRate:    85.0,
		TotalAmount:     10000.0,
		ReferenceNumber: "UTR-DBL-OVER",
		Allocations: []models.PaymentAllocationInput{
			{InvoiceID: "inv-dbl-1", ShipmentID: "ship-dbl-1", GrossAmount: 10000.0, AdvanceAdjusted: 0},
		},
	})
	if err == nil {
		t.Fatalf("expected cash payment exceeding PO total (8000 pre-paid + 10000 cash) to fail")
	}

	// Settle invoice with $2,000 cash + $8,000 advance adjustment -> MUST SUCCEED
	_, err = svc.CreatePayment(models.PaymentInput{
		PaymentDate:     "2026-11-22",
		SupplierID:      supID,
		PaymentType:     "SINGLE_INVOICE",
		PaymentMode:     "TT",
		Currency:        "USD",
		ExchangeRate:    85.0,
		TotalAmount:     2000.0,
		ReferenceNumber: "UTR-DBL-BAL",
		Allocations: []models.PaymentAllocationInput{
			{InvoiceID: "inv-dbl-1", ShipmentID: "ship-dbl-1", GrossAmount: 10000.0, AdvanceAdjusted: 8000.0},
		},
	})
	if err != nil {
		t.Fatalf("expected balanced settlement (2000 cash + 8000 adv) to succeed: %v", err)
	}

	candsAfter, err := svc.ListInvoicePaymentCandidates(supID)
	if err != nil {
		t.Fatalf("list candidates after: %v", err)
	}
	if len(candsAfter) != 0 {
		t.Fatalf("expected 0 unpaid candidates after full settlement, got %+v", candsAfter)
	}

	poAfter, err := svc.GetPurchaseOrder(po.ID)
	if err != nil {
		t.Fatalf("get PO after: %v", err)
	}
	if poAfter.TotalPaid != 10000.0 || poAfter.TotalBalance != 0.0 || poAfter.Status != "FULLY_PAID" {
		t.Fatalf("expected PO FULLY_PAID (10000/0), got totalPaid=%.2f totalBalance=%.2f status=%s", poAfter.TotalPaid, poAfter.TotalBalance, poAfter.Status)
	}

	recon, err := svc.GetAdvanceReconciliation(supID)
	if err != nil {
		t.Fatalf("get reconciliation: %v", err)
	}
	if recon[0].ReconciliationStatus != "FULLY_RECONCILED" || recon[0].VarianceType != "MATCHED" || recon[0].UnadjustedAdvance != 0 || recon[0].Invoices[0].BalanceRemaining != 0 {
		t.Fatalf("expected FULLY_RECONCILED / MATCHED with 0 balance, got %+v", recon[0])
	}
}

func TestPartAdvancePOSettlesAndZeroCashAdvanceAdjustment(t *testing.T) {
	svc, mgr := setupTestService(t)
	defer mgr.Close()

	var supID string
	if err := mgr.DB().QueryRow(`SELECT id FROM suppliers LIMIT 1`).Scan(&supID); err != nil {
		t.Fatalf("query supplier: %v", err)
	}

	// 1. 40/40/20 PO ($10,000) -> pay $4,000 advance -> $10,000 invoice -> pay $6,000 cash + $4,000 advance
	po1, err := svc.CreatePurchaseOrder(models.PurchaseOrderInput{
		PONumber: "PO-PART-001", PODate: "2026-11-10", SupplierID: supID, Currency: "USD",
		ExchangeRate: 85.0, Incoterm: "FOB", PaymentTermsPreset: "40_40_20",
		LineItems: []models.POLineItemInput{{PartNumber: "P-1", ItemDescription: "Item 1", Quantity: 100, Unit: "NOS", UnitPrice: 100}},
	})
	if err != nil {
		t.Fatalf("create po1: %v", err)
	}
	_, err = svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-11", SupplierID: supID, PaymentType: "PO_ADVANCE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 85.0, TotalAmount: 4000, ReferenceNumber: "UTR-P1-ADV",
		Allocations: []models.PaymentAllocationInput{{POID: po1.ID, POMilestoneID: po1.Milestones[0].ID, GrossAmount: 4000}},
	})
	if err != nil {
		t.Fatalf("pay po1 advance: %v", err)
	}
	seedTestInvoiceAndShipment(t, mgr, "ship-part-1", "inv-part-1", supID, "INV-PART-1", "2026-11-15", "USD", 10000, po1.ID)
	_, err = svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-20", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 85.0, TotalAmount: 6000, ReferenceNumber: "UTR-P1-BAL",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-part-1", ShipmentID: "ship-part-1", GrossAmount: 10000, AdvanceAdjusted: 4000}},
	})
	if err != nil {
		t.Fatalf("settle po1 invoice: %v", err)
	}
	po1After, _ := svc.GetPurchaseOrder(po1.ID)
	if po1After.Status != "FULLY_PAID" {
		t.Fatalf("expected part-advance PO1 status FULLY_PAID, got %s", po1After.Status)
	}

	// 2. 100% Advance PO ($5,000) -> zero-cash ADVANCE_ADJUSTMENT against $5,000 invoice
	po2, err := svc.CreatePurchaseOrder(models.PurchaseOrderInput{
		PONumber: "PO-ZERO-002", PODate: "2026-11-10", SupplierID: supID, Currency: "USD",
		ExchangeRate: 85.0, Incoterm: "FOB", PaymentTermsPreset: "100_ADVANCE",
		LineItems: []models.POLineItemInput{{PartNumber: "P-2", ItemDescription: "Item 2", Quantity: 50, Unit: "NOS", UnitPrice: 100}},
	})
	if err != nil {
		t.Fatalf("create po2: %v", err)
	}
	_, err = svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-11", SupplierID: supID, PaymentType: "PO_ADVANCE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 85.0, TotalAmount: 5000, ReferenceNumber: "UTR-P2-ADV",
		Allocations: []models.PaymentAllocationInput{{POID: po2.ID, POMilestoneID: po2.Milestones[0].ID, GrossAmount: 5000}},
	})
	if err != nil {
		t.Fatalf("pay po2 advance: %v", err)
	}
	seedTestInvoiceAndShipment(t, mgr, "ship-zero-1", "inv-zero-1", supID, "INV-ZERO-1", "2026-11-15", "USD", 5000, po2.ID)
	seedTestInvoiceAndShipment(t, mgr, "ship-zero-2", "inv-zero-2", supID, "INV-ZERO-2", "2026-11-16", "USD", 2000, po2.ID)

	adjPay, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-18", SupplierID: supID, PaymentType: "ADVANCE_ADJUSTMENT", PaymentMode: "WIRE_TRANSFER",
		Currency: "USD", ExchangeRate: 85.0, TotalAmount: 0,
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-zero-1", ShipmentID: "ship-zero-1", GrossAmount: 5000, AdvanceAdjusted: 5000}},
	})
	if err != nil {
		t.Fatalf("expected zero-cash ADVANCE_ADJUSTMENT to succeed: %v", err)
	}
	if adjPay.Status != "PROCESSED" {
		t.Fatalf("expected ADVANCE_ADJUSTMENT status PROCESSED, got %s", adjPay.Status)
	}

	// Second invoice on same PO must see 0 available advance and reject reuse
	cands, _ := svc.ListInvoicePaymentCandidates(supID)
	for _, c := range cands {
		if c.InvoiceID == "inv-zero-2" && c.AvailablePOAdvance != 0 {
			t.Fatalf("expected 0 available PO advance after full adjustment, got %.2f", c.AvailablePOAdvance)
		}
	}
	_, err = svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-19", SupplierID: supID, PaymentType: "ADVANCE_ADJUSTMENT", PaymentMode: "WIRE_TRANSFER",
		Currency: "USD", ExchangeRate: 85.0, TotalAmount: 0,
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-zero-2", ShipmentID: "ship-zero-2", GrossAmount: 2000, AdvanceAdjusted: 2000}},
	})
	if err == nil {
		t.Fatalf("expected reusing exhausted PO advance on second invoice to fail")
	}
}

func TestServerValidationSupplierCurrencyOverpaymentAndEURO(t *testing.T) {
	svc, mgr := setupTestService(t)
	defer mgr.Close()

	rows, err := mgr.DB().Query(`SELECT id FROM suppliers ORDER BY id LIMIT 2`)
	if err != nil {
		t.Fatalf("query suppliers: %v", err)
	}
	var sup1, sup2 string
	if rows.Next() {
		_ = rows.Scan(&sup1)
	}
	if rows.Next() {
		_ = rows.Scan(&sup2)
	}
	rows.Close()
	if sup2 == "" {
		sup2 = "SUP-TEST-2"
		_, err = mgr.DB().Exec(`INSERT INTO suppliers (id, supplier_name, country, email, is_active) VALUES (?, 'Second Supplier', 'DE', 'sup2@de.example', 1)`, sup2)
		if err != nil {
			t.Fatalf("insert sup2: %v", err)
		}
	}

	seedTestInvoiceAndShipment(t, mgr, "ship-val-eur", "inv-val-eur", sup1, "INV-EURO-1", "2026-11-10", "EURO", 3000, "")
	seedTestInvoiceAndShipment(t, mgr, "ship-val-sup2", "inv-val-sup2", sup2, "INV-SUP2-1", "2026-11-10", "USD", 1000, "")

	// 1. Cross-supplier allocation -> MUST FAIL
	_, err = svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-20", SupplierID: sup1, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 85.0, TotalAmount: 1000, ReferenceNumber: "UTR-CROSS-SUP",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-val-sup2", GrossAmount: 1000}},
	})
	if err == nil {
		t.Fatalf("expected cross-supplier allocation to fail")
	}

	// 2. Cross-currency allocation (USD payment to EURO invoice) -> MUST FAIL
	_, err = svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-20", SupplierID: sup1, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 85.0, TotalAmount: 3000, ReferenceNumber: "UTR-CROSS-CUR",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-val-eur", GrossAmount: 3000}},
	})
	if err == nil {
		t.Fatalf("expected cross-currency allocation (USD vs EURO) to fail")
	}

	// 3. TotalAmount mismatch -> MUST FAIL
	_, err = svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-20", SupplierID: sup1, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "EUR", ExchangeRate: 92.0, TotalAmount: 2500, ReferenceNumber: "UTR-SUM-MISMATCH",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-val-eur", GrossAmount: 3000}},
	})
	if err == nil {
		t.Fatalf("expected TotalAmount mismatch to fail")
	}

	// 4. Negative net (advanceAdjusted + deductions > grossAmount) -> MUST FAIL
	_, err = svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-20", SupplierID: sup1, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "EUR", ExchangeRate: 92.0, TotalAmount: 0, ReferenceNumber: "UTR-NEG-NET",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-val-eur", GrossAmount: 1000, Deductions: 1200}},
	})
	if err == nil {
		t.Fatalf("expected negative net amount to fail")
	}

	// 5. Overpayment beyond invoice balance -> MUST FAIL
	_, err = svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-20", SupplierID: sup1, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "EUR", ExchangeRate: 92.0, TotalAmount: 3500, ReferenceNumber: "UTR-OVERPAY",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-val-eur", GrossAmount: 3500}},
	})
	if err == nil {
		t.Fatalf("expected invoice overpayment to fail")
	}

	// 6. Normalized EURO <-> EUR payment -> MUST SUCCEED
	eurPay, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-20", SupplierID: sup1, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "EUR", ExchangeRate: 92.0, TotalAmount: 3000, ReferenceNumber: "UTR-EUR-OK",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-val-eur", GrossAmount: 3000}},
	})
	if err != nil {
		t.Fatalf("expected EUR payment against EURO invoice to succeed: %v", err)
	}
	if eurPay.Currency != "EUR" {
		t.Fatalf("expected normalized currency EUR, got %s", eurPay.Currency)
	}
}

func TestDraftReservesBalanceAndCancelledExcluded(t *testing.T) {
	svc, mgr := setupTestService(t)
	defer mgr.Close()

	var supID string
	if err := mgr.DB().QueryRow(`SELECT id FROM suppliers LIMIT 1`).Scan(&supID); err != nil {
		t.Fatalf("query supplier: %v", err)
	}

	po, err := svc.CreatePurchaseOrder(models.PurchaseOrderInput{
		PONumber: "PO-DRAFT-001", PODate: "2026-11-10", SupplierID: supID, Currency: "USD",
		ExchangeRate: 85.0, Incoterm: "FOB", PaymentTermsPreset: "100_ADVANCE",
		LineItems: []models.POLineItemInput{{PartNumber: "P-D", ItemDescription: "Draft Item", Quantity: 50, Unit: "NOS", UnitPrice: 100}},
	})
	if err != nil {
		t.Fatalf("create PO: %v", err)
	}
	seedTestInvoiceAndShipment(t, mgr, "ship-draft-1", "inv-draft-1", supID, "INV-DRAFT-1", "2026-11-15", "USD", 5000, po.ID)

	// Blank UTR forces DRAFT status
	draftPay, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-20", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 85.0, TotalAmount: 3000, ReferenceNumber: "",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-draft-1", GrossAmount: 3000}},
	})
	if err != nil {
		t.Fatalf("create draft payment: %v", err)
	}
	if draftPay.Status != "DRAFT" {
		t.Fatalf("expected blank UTR to create DRAFT payment, got %s", draftPay.Status)
	}

	cands, err := svc.ListInvoicePaymentCandidates(supID)
	if err != nil {
		t.Fatalf("list candidates: %v", err)
	}
	if len(cands) != 1 || cands[0].DraftReserved != 3000.0 || cands[0].PendingBalance != 2000.0 {
		t.Fatalf("expected DraftReserved=3000 and PendingBalance=2000, got %+v", cands)
	}

	// Second draft for $3,000 must fail (only $2,000 remaining)
	_, err = svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-21", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 85.0, TotalAmount: 3000, Status: "DRAFT",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-draft-1", GrossAmount: 3000}},
	})
	if err == nil {
		t.Fatalf("expected second draft exceeding remaining balance to fail")
	}

	// Cancel draft payment -> balance returns to 5000, and PO with only cancelled payment can be deleted
	if _, err := mgr.DB().Exec(`UPDATE payments SET status = 'CANCELLED' WHERE id = ?`, draftPay.ID); err != nil {
		t.Fatalf("cancel payment: %v", err)
	}
	candsAfter, _ := svc.ListInvoicePaymentCandidates(supID)
	if len(candsAfter) != 1 || candsAfter[0].PendingBalance != 5000.0 || candsAfter[0].DraftReserved != 0 {
		t.Fatalf("expected PendingBalance=5000 after cancellation, got %+v", candsAfter)
	}

	// Also verify DeletePurchaseOrder ignores CANCELLED payments
	poCancelPay, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-21", SupplierID: supID, PaymentType: "PO_ADVANCE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 85.0, TotalAmount: 1000, Status: "DRAFT",
		Allocations: []models.PaymentAllocationInput{{POID: po.ID, GrossAmount: 1000}},
	})
	if err != nil {
		t.Fatalf("create PO draft: %v", err)
	}
	if _, err := mgr.DB().Exec(`UPDATE payments SET status = 'CANCELLED' WHERE id = ?`, poCancelPay.ID); err != nil {
		t.Fatalf("cancel PO draft: %v", err)
	}
	if err := svc.DeletePurchaseOrder(po.ID); err != nil {
		t.Fatalf("expected DeletePurchaseOrder to succeed when only CANCELLED payments exist, got %v", err)
	}
}

func TestVoucherNumberingFYSequentialNoCollision(t *testing.T) {
	svc, mgr := setupTestService(t)
	defer mgr.Close()

	var supID string
	if err := mgr.DB().QueryRow(`SELECT id FROM suppliers LIMIT 1`).Scan(&supID); err != nil {
		t.Fatalf("query supplier: %v", err)
	}
	seedTestInvoiceAndShipment(t, mgr, "ship-seq-1", "inv-seq-1", supID, "INV-SEQ-1", "2026-11-01", "USD", 10000, "")

	for i := 1; i <= 5; i++ {
		p, err := svc.CreatePayment(models.PaymentInput{
			PaymentDate: "2026-12-28", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
			Currency: "USD", ExchangeRate: 85.0, TotalAmount: 100, ReferenceNumber: "UTR-SEQ-" + string(rune('0'+i)),
			Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-seq-1", GrossAmount: 100}},
		})
		if err != nil {
			t.Fatalf("create payment %d: %v", i, err)
		}
		want := "PAY/26-27/000" + string(rune('0'+i))
		if p.VoucherNumber != want {
			t.Fatalf("expected voucher %s, got %s", want, p.VoucherNumber)
		}
	}

	nextFY, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2027-04-05", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 85.0, TotalAmount: 100, ReferenceNumber: "UTR-SEQ-NEXTFY",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-seq-1", GrossAmount: 100}},
	})
	if err != nil {
		t.Fatalf("create next FY payment: %v", err)
	}
	if nextFY.VoucherNumber != "PAY/27-28/0001" {
		t.Fatalf("expected PAY/27-28/0001, got %s", nextFY.VoucherNumber)
	}
}

func TestLegacyAndCurrentExchangeRateINREquivalent(t *testing.T) {
	svc, mgr := setupTestService(t)
	defer mgr.Close()

	var supID string
	if err := mgr.DB().QueryRow(`SELECT id FROM suppliers LIMIT 1`).Scan(&supID); err != nil {
		t.Fatalf("query supplier: %v", err)
	}
	seedTestInvoiceAndShipment(t, mgr, "ship-fx-usd", "inv-fx-usd", supID, "INV-FX-USD", "2026-11-01", "USD", 5000, "")
	seedTestInvoiceAndShipment(t, mgr, "ship-fx-inr", "inv-fx-inr", supID, "INV-FX-INR", "2026-11-01", "INR", 50000, "")

	pRated, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-10", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 84.50, TotalAmount: 1000, ReferenceNumber: "UTR-FX-1",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-fx-usd", GrossAmount: 1000}},
	})
	if err != nil {
		t.Fatalf("create rated USD payment: %v", err)
	}
	if pRated.INREquivalent == nil || *pRated.INREquivalent != 84500.0 {
		t.Fatalf("expected INREquivalent=84500.0, got %+v", pRated.INREquivalent)
	}

	pUnrated, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-11", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 1.0, TotalAmount: 1000, Status: "DRAFT",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-fx-usd", GrossAmount: 1000}},
	})
	if err != nil {
		t.Fatalf("create unrated USD draft: %v", err)
	}
	if pUnrated.INREquivalent != nil {
		t.Fatalf("expected INREquivalent=nil when non-INR exchange_rate=1.0, got %.2f", *pUnrated.INREquivalent)
	}

	pINR, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-12", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "RTGS",
		Currency: "INR", ExchangeRate: 0, TotalAmount: 50000, ReferenceNumber: "UTR-FX-INR",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-fx-inr", GrossAmount: 50000}},
	})
	if err != nil {
		t.Fatalf("create INR payment: %v", err)
	}
	if pINR.ExchangeRate != 1.0 || pINR.INREquivalent == nil || *pINR.INREquivalent != 50000.0 {
		t.Fatalf("expected INR payment ExchangeRate=1.0 & INREquivalent=50000.0, got fx=%.2f inr=%+v", pINR.ExchangeRate, pINR.INREquivalent)
	}
}

func TestCompanyBankAccountsCRUDAndSameBankWarning(t *testing.T) {
	svc, mgr := setupTestService(t)
	defer mgr.Close()

	shinhan, err := svc.SaveCompanyBankAccount(models.CompanyBankAccountInput{
		BankName: "Shinhan Bank", AccountNumber: "SHIN-001", BranchName: "Chennai",
		IFSCCode: "SHBK0000001", SWIFTCode: "SHBKINBB", ADCode: "AD001",
		SupportedCurrencies: "USD,KRW", IsDefault: true,
	})
	if err != nil {
		t.Fatalf("save Shinhan Bank: %v", err)
	}
	hana, err := svc.SaveCompanyBankAccount(models.CompanyBankAccountInput{
		BankName: "KEB Hana Bank", AccountNumber: "HANA-002", BranchName: "Chennai",
		SWIFTCode: "KOEXINBB", SupportedCurrencies: "USD,KRW", IsDefault: false,
	})
	if err != nil {
		t.Fatalf("save KEB Hana Bank: %v", err)
	}
	citi, err := svc.SaveCompanyBankAccount(models.CompanyBankAccountInput{
		BankName: "Citi Bank", AccountNumber: "CITI-003", BranchName: "Chennai",
		SWIFTCode: "CITIINBX", SupportedCurrencies: "USD,EUR,INR", IsDefault: false,
	})
	if err != nil {
		t.Fatalf("save Citi Bank: %v", err)
	}

	list, err := svc.ListCompanyBankAccounts(false)
	if err != nil || len(list) != 3 {
		t.Fatalf("expected 3 active bank accounts, got %d (err=%v)", len(list), err)
	}
	if !shinhan.IsDefault || list[0].ID != shinhan.ID {
		t.Fatalf("expected Shinhan Bank to be default first, got %+v", list)
	}

	// Delete unused KEB Hana -> hard deleted
	if err := svc.DeleteCompanyBankAccount(hana.ID); err != nil {
		t.Fatalf("delete unused bank account: %v", err)
	}
	listAfterDel, _ := svc.ListCompanyBankAccounts(true)
	if len(listAfterDel) != 2 {
		t.Fatalf("expected 2 bank accounts after hard delete, got %d", len(listAfterDel))
	}

	// Create PO & pay advance via Shinhan Bank
	var supID string
	_ = mgr.DB().QueryRow(`SELECT id FROM suppliers LIMIT 1`).Scan(&supID)
	po, err := svc.CreatePurchaseOrder(models.PurchaseOrderInput{
		PONumber: "PO-BANK-001", PODate: "2026-11-15", SupplierID: supID, Currency: "USD",
		ExchangeRate: 85.0, Incoterm: "FOB", PaymentTermsPreset: "40_40_20",
		LineItems: []models.POLineItemInput{{PartNumber: "P-BK", ItemDescription: "Part", Quantity: 10, Unit: "NOS", UnitPrice: 100}},
	})
	if err != nil {
		t.Fatalf("create PO: %v", err)
	}

	_, err = svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-16", SupplierID: supID, PaymentType: "PO_ADVANCE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 85.0, TotalAmount: 400, BankAccountID: shinhan.ID,
		ReferenceNumber: "UTR-SHIN-1",
		Allocations:     []models.PaymentAllocationInput{{POID: po.ID, POMilestoneID: po.Milestones[0].ID, GrossAmount: 400}},
	})
	if err != nil {
		t.Fatalf("create advance via Shinhan: %v", err)
	}

	// Check same-bank warning: Citi Bank -> warning; Shinhan Bank -> no warning
	warnings, err := svc.CheckPOSameBankWarning([]string{po.ID}, citi.ID, "")
	if err != nil {
		t.Fatalf("check bank warning: %v", err)
	}
	if len(warnings) != 1 || warnings[0].AdvanceBankName != "Shinhan Bank" || warnings[0].SelectedBankName != "Citi Bank" {
		t.Fatalf("expected mismatch warning Shinhan -> Citi, got %+v", warnings)
	}
	noWarnings, err := svc.CheckPOSameBankWarning([]string{po.ID}, shinhan.ID, "")
	if err != nil || len(noWarnings) != 0 {
		t.Fatalf("expected 0 warnings for same Shinhan Bank, got %+v (err=%v)", noWarnings, err)
	}

	// Deleting referenced Shinhan Bank should soft-deactivate it
	if err := svc.DeleteCompanyBankAccount(shinhan.ID); err != nil {
		t.Fatalf("soft-deactivate referenced bank: %v", err)
	}
	activeOnly, _ := svc.ListCompanyBankAccounts(false)
	allInclInactive, _ := svc.ListCompanyBankAccounts(true)
	if len(activeOnly) != 1 || len(allInclInactive) != 2 {
		t.Fatalf("expected 1 active and 2 total after soft-deactivate, got active=%d total=%d", len(activeOnly), len(allInclInactive))
	}
}

func TestDraftConfirmCancelLifecycleAndRBAC(t *testing.T) {
	// Part A: Admin lifecycle (Draft -> Confirm validation -> Confirm success -> Cancel release)
	svc, mgr := setupTestService(t)
	defer mgr.Close()

	var supID string
	_ = mgr.DB().QueryRow(`SELECT id FROM suppliers LIMIT 1`).Scan(&supID)
	po, err := svc.CreatePurchaseOrder(models.PurchaseOrderInput{
		PONumber: "PO-LIFE-001", PODate: "2026-11-10", SupplierID: supID, Currency: "USD",
		ExchangeRate: 85.0, Incoterm: "FOB", PaymentTermsPreset: "100_ADVANCE",
		LineItems: []models.POLineItemInput{{PartNumber: "P-LF", ItemDescription: "Part", Quantity: 10, Unit: "NOS", UnitPrice: 100}},
	})
	if err != nil {
		t.Fatalf("create PO: %v", err)
	}
	seedTestInvoiceAndShipment(t, mgr, "ship-life-1", "inv-life-1", supID, "INV-LIFE-1", "2026-11-12", "USD", 1000, po.ID)

	draft, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-20", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 1.0, TotalAmount: 1000, Status: "DRAFT",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-life-1", GrossAmount: 1000}},
	})
	if err != nil {
		t.Fatalf("create draft: %v", err)
	}
	if draft.Status != "DRAFT" || draft.INREquivalent != nil {
		t.Fatalf("expected DRAFT with nil INREquivalent, got status=%s inr=%+v", draft.Status, draft.INREquivalent)
	}

	// Confirm without UTR or with FX=1.0 must fail
	if _, err := svc.ConfirmPayment(models.ConfirmPaymentInput{PaymentID: draft.ID, ExchangeRate: 85.25}); err == nil {
		t.Fatalf("expected ConfirmPayment without UTR to fail")
	}
	if _, err := svc.ConfirmPayment(models.ConfirmPaymentInput{PaymentID: draft.ID, ReferenceNumber: "UTR-LIFE-1", ExchangeRate: 1.0}); err == nil {
		t.Fatalf("expected ConfirmPayment with FX=1.0 for USD to fail")
	}

	confirmed, err := svc.ConfirmPayment(models.ConfirmPaymentInput{
		PaymentID:       draft.ID,
		ReferenceNumber: "UTR-LIFE-1",
		ExchangeRate:    85.25,
		ValueDate:       "2026-11-21",
	})
	if err != nil {
		t.Fatalf("ConfirmPayment failed: %v", err)
	}
	if confirmed.Status != "PROCESSED" || confirmed.INREquivalent == nil || *confirmed.INREquivalent != 85250.0 || confirmed.ApprovedBy != "admin" {
		t.Fatalf("unexpected confirmed payment: %+v", confirmed)
	}

	// Cancel without reason must fail
	if _, err := svc.CancelPayment(confirmed.ID, "   "); err == nil {
		t.Fatalf("expected CancelPayment with empty reason to fail")
	}
	cancelled, err := svc.CancelPayment(confirmed.ID, "Duplicate entry")
	if err != nil {
		t.Fatalf("CancelPayment failed: %v", err)
	}
	if cancelled.Status != "CANCELLED" || cancelled.CancelReason != "Duplicate entry" {
		t.Fatalf("unexpected cancelled payment: %+v", cancelled)
	}

	cands, _ := svc.ListInvoicePaymentCandidates(supID)
	if len(cands) != 1 || cands[0].PendingBalance != 1000.0 {
		t.Fatalf("expected invoice balance 1000 restored after CancelPayment, got %+v", cands)
	}

	// Part B: Operator RBAC (can Draft & Update Draft, cannot Create PROCESSED / Confirm / Cancel)
	dbPath2 := filepath.Join(t.TempDir(), "test_rbac_op.db")
	mgr2, err := connection.OpenEncrypted(dbPath2, "test-key-op-01")
	if err != nil {
		t.Fatalf("open db2: %v", err)
	}
	defer mgr2.Close()
	if _, err := migrations.Run(context.Background(), mgr2.DB(), "1.0.0", nil); err != nil {
		t.Fatalf("migrate db2: %v", err)
	}
	aud2 := audit.NewService(mgr2.DB())
	sec2 := security.NewService(mgr2.DB(), false, aud2)
	if _, err := sec2.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("setup db2: %v", err)
	}
	if err := sec2.AssignUserRole("admin", string(security.RoleOperator)); err != nil {
		t.Fatalf("assign operator role: %v", err)
	}
	if _, err := sec2.Authenticate("admin", "StrongPass1!", false); err != nil {
		t.Fatalf("re-authenticate as operator: %v", err)
	}
	opSvc := payment_po.NewService(mgr2.DB(), sec2, aud2)
	var supID2 string
	_ = mgr2.DB().QueryRow(`SELECT id FROM suppliers LIMIT 1`).Scan(&supID2)
	seedTestInvoiceAndShipment(t, mgr2, "ship-op-1", "inv-op-1", supID2, "INV-OP-1", "2026-11-12", "USD", 500, "")

	opDraft, err := opSvc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-20", SupplierID: supID2, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 1.0, TotalAmount: 500, Status: "DRAFT",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-op-1", GrossAmount: 500}},
	})
	if err != nil {
		t.Fatalf("operator should be able to create DRAFT: %v", err)
	}
	if _, err := opSvc.UpdatePayment(models.UpdatePaymentInput{PaymentID: opDraft.ID, Notes: "Operator note"}); err != nil {
		t.Fatalf("operator should be able to update DRAFT: %v", err)
	}
	if _, err := opSvc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-20", SupplierID: supID2, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 85.0, TotalAmount: 500, Status: "PROCESSED", ReferenceNumber: "UTR-OP",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-op-1", GrossAmount: 500}},
	}); err == nil {
		t.Fatalf("operator must NOT be allowed to create PROCESSED payment directly")
	}
	if _, err := opSvc.ConfirmPayment(models.ConfirmPaymentInput{PaymentID: opDraft.ID, ReferenceNumber: "UTR-OP", ExchangeRate: 85.0}); err == nil {
		t.Fatalf("operator must NOT be allowed to ConfirmPayment")
	}
	if _, err := opSvc.CancelPayment(opDraft.ID, "test"); err == nil {
		t.Fatalf("operator must NOT be allowed to CancelPayment")
	}
}

func TestGetPaymentSummaryMultiCurrencyAndUnrated(t *testing.T) {
	svc, mgr := setupTestService(t)
	defer mgr.Close()

	var supID string
	_ = mgr.DB().QueryRow(`SELECT id FROM suppliers LIMIT 1`).Scan(&supID)
	seedTestInvoiceAndShipment(t, mgr, "ship-sum-usd", "inv-sum-usd", supID, "INV-SUM-USD", "2026-11-01", "USD", 5000, "")
	seedTestInvoiceAndShipment(t, mgr, "ship-sum-krw", "inv-sum-krw", supID, "INV-SUM-KRW", "2026-11-02", "KRW", 1000000, "")
	seedTestInvoiceAndShipment(t, mgr, "ship-sum-eur", "inv-sum-eur", supID, "INV-SUM-EUR", "2026-11-03", "EURO", 2000, "")

	_, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-10", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 85.0, TotalAmount: 1000, ReferenceNumber: "UTR-SUM-1",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-sum-usd", GrossAmount: 1000}},
	})
	if err != nil {
		t.Fatalf("create USD payment: %v", err)
	}
	_, err = svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-11", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "KRW", ExchangeRate: 1.0, TotalAmount: 500000, Status: "DRAFT",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-sum-krw", GrossAmount: 500000}},
	})
	if err != nil {
		t.Fatalf("create KRW draft: %v", err)
	}
	_, err = svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-12", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "EUR", ExchangeRate: 92.0, TotalAmount: 500, ReferenceNumber: "UTR-SUM-2",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-sum-eur", GrossAmount: 500}},
	})
	if err != nil {
		t.Fatalf("create EUR payment: %v", err)
	}
	cancelledPay, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-13", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 85.0, TotalAmount: 500, ReferenceNumber: "UTR-SUM-CXL",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-sum-usd", GrossAmount: 500}},
	})
	if err != nil {
		t.Fatalf("create USD payment to cancel: %v", err)
	}
	if _, err := svc.CancelPayment(cancelledPay.ID, "Cancelled for test"); err != nil {
		t.Fatalf("cancel payment: %v", err)
	}

	sum, err := svc.GetPaymentSummary(models.PaymentPageRequest{})
	if err != nil {
		t.Fatalf("GetPaymentSummary: %v", err)
	}
	if sum.TotalVouchers != 4 || sum.ProcessedCount != 2 || sum.DraftCount != 1 || sum.CancelledCount != 1 {
		t.Fatalf("unexpected counts in summary: %+v", sum)
	}
	if sum.UnratedNonINRCount != 1 {
		t.Fatalf("expected UnratedNonINRCount=1 (KRW draft), got %d", sum.UnratedNonINRCount)
	}
	// Rated INR = 1000*85 + 500*92 = 85000 + 46000 = 131000 (cancelled USD excluded)
	if sum.TotalINREquivalent != 131000.0 {
		t.Fatalf("expected TotalINREquivalent=131000.0, got %.2f", sum.TotalINREquivalent)
	}
	if len(sum.ByCurrency) != 3 || sum.ByCurrency[0].Currency != "KRW" || sum.ByCurrency[1].Currency != "USD" || sum.ByCurrency[2].Currency != "EUR" {
		t.Fatalf("expected 3 currencies (KRW, USD, EUR), got %+v", sum.ByCurrency)
	}
}

func TestGeneratePaymentAnnexureUsesCompanyProfile(t *testing.T) {
	svc, mgr := setupTestService(t)
	defer mgr.Close()

	_, err := mgr.DB().Exec(`UPDATE company_profile SET name = 'INZI Controls - ICI', bank_name = 'Shinhan Bank', account_number = 'SHIN-999' WHERE id = 'comp_default'`)
	if err != nil {
		t.Fatalf("update company_profile: %v", err)
	}

	var supID string
	_ = mgr.DB().QueryRow(`SELECT id FROM suppliers LIMIT 1`).Scan(&supID)
	seedTestInvoiceAndShipment(t, mgr, "ship-annx-1", "inv-annx-1", supID, "INV-ANNX-1", "2026-11-01", "USD", 1000, "")

	pay, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-10", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 85.0, TotalAmount: 1000, ReferenceNumber: "UTR-ANNX-1",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-annx-1", GrossAmount: 1000}},
	})
	if err != nil {
		t.Fatalf("create payment: %v", err)
	}

	annx, err := svc.GeneratePaymentAnnexure(pay.ID, "")
	if err != nil {
		t.Fatalf("GeneratePaymentAnnexure: %v", err)
	}
	if annx.RemitterCompany != "INZI Controls - ICI" {
		t.Fatalf("expected RemitterCompany 'INZI Controls - ICI', got %q", annx.RemitterCompany)
	}
	if annx.RemitterBank != "Shinhan Bank" || annx.RemitterAccount != "SHIN-999" {
		t.Fatalf("expected fallback remitter bank Shinhan Bank / SHIN-999, got %q / %q", annx.RemitterBank, annx.RemitterAccount)
	}
}

func TestAnnexureDocumentDateCustomsAndCurrencyWords(t *testing.T) {
	svc, mgr := setupTestService(t)
	defer mgr.Close()

	_, err := mgr.DB().Exec(`UPDATE company_profile SET name = 'INZI Controls - ICI', iec_code = 'IEC1234567', gstin = '33AAACI1234A1Z5', pan = 'AAACI1234A' WHERE id = 'comp_default'`)
	if err != nil {
		t.Fatalf("update company_profile: %v", err)
	}

	var supID string
	_ = mgr.DB().QueryRow(`SELECT id FROM suppliers LIMIT 1`).Scan(&supID)

	_, err = mgr.DB().Exec(`
		INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount)
		VALUES ('boe-p2-1', 'BE-990011', '2026-10-18', 'INMAA4', 100000, 10000)`)
	if err != nil {
		t.Fatalf("insert boe: %v", err)
	}
	_, err = mgr.DB().Exec(`
		INSERT INTO shipments (
			id, supplier_id, invoice_number, invoice_date, goods_category,
			invoice_value, invoice_currency, incoterm, bl_awb_number, bl_awb_date, boe_id, is_frozen
		) VALUES ('ship-p2-1', ?, 'INV-P2-001', '2026-10-05', 'Parts', 125000, 'INR', 'CIF', 'BL-887766', '2026-10-08', 'boe-p2-1', 0)`, supID)
	if err != nil {
		t.Fatalf("insert shipment: %v", err)
	}
	_, err = mgr.DB().Exec(`INSERT INTO invoices (id, shipment_id, status, line_total_decimals, invoice_total_decimals) VALUES ('inv-p2-1', 'ship-p2-1', 'FINALIZED', 2, 2)`)
	if err != nil {
		t.Fatalf("insert invoice: %v", err)
	}

	payINR, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-20", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "RTGS",
		Currency: "INR", ExchangeRate: 1.0, TotalAmount: 125000, ReferenceNumber: "UTR-INR-P2",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-p2-1", GrossAmount: 125000}},
	})
	if err != nil {
		t.Fatalf("create INR payment: %v", err)
	}

	annx, err := svc.GeneratePaymentAnnexure(payINR.ID, "")
	if err != nil {
		t.Fatalf("GeneratePaymentAnnexure: %v", err)
	}
	if annx.Items[0].DocumentDate != "2026-10-05" {
		t.Fatalf("expected DocumentDate = invoice_date '2026-10-05', got %q", annx.Items[0].DocumentDate)
	}
	if annx.Items[0].BLAWBNumber != "BL-887766" || annx.Items[0].BOENumber != "BE-990011" || annx.Items[0].Incoterm != "CIF" {
		t.Fatalf("expected BL/BOE/Incoterm populated, got %+v", annx.Items[0])
	}
	if annx.RemitterIEC != "IEC1234567" || annx.RemitterGSTIN != "33AAACI1234A1Z5" {
		t.Fatalf("expected IEC/GSTIN populated, got iec=%q gstin=%q", annx.RemitterIEC, annx.RemitterGSTIN)
	}
	if !strings.Contains(annx.NetAmountInWords, "Lakh") {
		t.Fatalf("expected Indian numbering (Lakh) for INR 125000, got %q", annx.NetAmountInWords)
	}

	// Verify KRW (zero-decimal) & GBP (Pence) words
	seedTestInvoiceAndShipment(t, mgr, "ship-p2-krw", "inv-p2-krw", supID, "INV-P2-KRW", "2026-10-10", "KRW", 50000, "")
	payKRW, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-20", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "KRW", ExchangeRate: 0.06, TotalAmount: 50000, ReferenceNumber: "UTR-KRW-P2",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-p2-krw", GrossAmount: 50000}},
	})
	if err != nil {
		t.Fatalf("create KRW payment: %v", err)
	}
	annxKRW, _ := svc.GeneratePaymentAnnexure(payKRW.ID, "")
	if strings.Contains(annxKRW.NetAmountInWords, "Cents") || annxKRW.NetAmountInWords != "KRW Fifty Thousand Only" {
		t.Fatalf("expected zero-decimal KRW words without Cents, got %q", annxKRW.NetAmountInWords)
	}

	seedTestInvoiceAndShipment(t, mgr, "ship-p2-gbp", "inv-p2-gbp", supID, "INV-P2-GBP", "2026-10-10", "GBP", 100.50, "")
	payGBP, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-20", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "GBP", ExchangeRate: 105.0, TotalAmount: 100.50, ReferenceNumber: "UTR-GBP-P2",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-p2-gbp", GrossAmount: 100.50}},
	})
	if err != nil {
		t.Fatalf("create GBP payment: %v", err)
	}
	annxGBP, _ := svc.GeneratePaymentAnnexure(payGBP.ID, "")
	if !strings.Contains(annxGBP.NetAmountInWords, "Pence") {
		t.Fatalf("expected Pence in GBP words, got %q", annxGBP.NetAmountInWords)
	}
}

func TestMonthlyApprovalBatchCreationGroupingSkippingAndCancellation(t *testing.T) {
	svc, mgr := setupTestService(t)
	defer mgr.Close()

	rows, _ := mgr.DB().Query(`SELECT id FROM suppliers ORDER BY id LIMIT 2`)
	var sup1, sup2 string
	if rows.Next() {
		_ = rows.Scan(&sup1)
	}
	if rows.Next() {
		_ = rows.Scan(&sup2)
	}
	rows.Close()
	if sup2 == "" {
		sup2 = "SUP-BATCH-2"
		_, _ = mgr.DB().Exec(`INSERT INTO suppliers (id, supplier_name, country, email, is_active) VALUES (?, 'Sup Two', 'FR', 'sup2@fr.example', 1)`, sup2)
	}
	_, _ = mgr.DB().Exec(`UPDATE suppliers SET swift_code = '' WHERE id = ?`, sup2)

	// Sup1: 2 KRW + 1 USD; Sup2: 1 EURO + 1 already-paid USD
	seedTestInvoiceAndShipment(t, mgr, "ship-b-1", "inv-b-1", sup1, "INV-B-K1", "2026-11-01", "KRW", 1000000, "")
	seedTestInvoiceAndShipment(t, mgr, "ship-b-2", "inv-b-2", sup1, "INV-B-K2", "2026-11-02", "KRW", 2000000, "")
	seedTestInvoiceAndShipment(t, mgr, "ship-b-3", "inv-b-3", sup1, "INV-B-U1", "2026-11-03", "USD", 5000, "")
	seedTestInvoiceAndShipment(t, mgr, "ship-b-4", "inv-b-4", sup2, "INV-B-E1", "2026-11-04", "EURO", 3000, "")
	seedTestInvoiceAndShipment(t, mgr, "ship-b-paid", "inv-b-paid", sup2, "INV-B-PAID", "2026-11-05", "USD", 1000, "")

	_, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-10", SupplierID: sup2, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 85.0, TotalAmount: 1000, ReferenceNumber: "UTR-B-PAID",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-b-paid", GrossAmount: 1000}},
	})
	if err != nil {
		t.Fatalf("pay inv-b-paid: %v", err)
	}

	batch, err := svc.CreateApprovalBatch(models.CreateApprovalBatchInput{
		BatchMonth:  "November-2026",
		PaymentDate: "2026-11-30",
		ShipmentIDs: []string{"ship-b-1", "ship-b-2", "ship-b-3", "ship-b-4", "ship-b-paid"},
	})
	if err != nil {
		t.Fatalf("CreateApprovalBatch: %v", err)
	}
	if batch.BatchNumber != "MAB/26-27/0001" {
		t.Fatalf("expected MAB/26-27/0001, got %s", batch.BatchNumber)
	}
	if batch.VoucherCount != 3 || batch.DraftCount != 3 || batch.InvoiceCount != 4 || batch.SupplierCount != 2 {
		t.Fatalf("unexpected batch counts: %+v", batch)
	}
	if len(batch.SkippedInvoices) != 1 || batch.SkippedInvoices[0].InvoiceNumber != "INV-B-PAID" {
		t.Fatalf("expected INV-B-PAID skipped, got %+v", batch.SkippedInvoices)
	}

	// Double-batching must fail (all 4 payable invoices are now reserved by DRAFT vouchers)
	if _, err := svc.CreateApprovalBatch(models.CreateApprovalBatchInput{
		BatchMonth:  "November-2026",
		ShipmentIDs: []string{"ship-b-1"},
	}); err == nil {
		t.Fatalf("expected re-batching reserved invoice to fail")
	}

	annx, err := svc.GetApprovalBatchAnnexure(batch.ID)
	if err != nil {
		t.Fatalf("GetApprovalBatchAnnexure: %v", err)
	}
	if len(annx.Rows) != 4 || len(annx.SupplierSubtotals) != 3 || len(annx.CurrencyTotals) != 3 {
		t.Fatalf("unexpected batch annexure shape: rows=%d subs=%d curr=%d", len(annx.Rows), len(annx.SupplierSubtotals), len(annx.CurrencyTotals))
	}
	foundMissingSwift := false
	for _, sub := range annx.SupplierSubtotals {
		if sub.SupplierID == sup2 && sub.MissingSwiftWarning {
			foundMissingSwift = true
		}
	}
	if !foundMissingSwift {
		t.Fatalf("expected MissingSwiftWarning=true for sup2")
	}

	approved, err := svc.ApproveApprovalBatch(batch.ID)
	if err != nil || approved.Status != "APPROVED" {
		t.Fatalf("expected APPROVED batch, got %+v (err=%v)", approved, err)
	}

	// Cancel batch -> cancels all 3 DRAFT vouchers and releases invoices
	cancelled, err := svc.CancelApprovalBatch(batch.ID, "Superseded by revised schedule")
	if err != nil || cancelled.Status != "CANCELLED" {
		t.Fatalf("expected CANCELLED batch, got %+v (err=%v)", cancelled, err)
	}
	cands1, _ := svc.ListInvoicePaymentCandidates(sup1)
	if len(cands1) != 3 {
		t.Fatalf("expected 3 unpaid candidates restored for sup1, got %d", len(cands1))
	}

	// Create a second batch, confirm 1 voucher, then verify CancelApprovalBatch is blocked
	batch2, err := svc.CreateApprovalBatch(models.CreateApprovalBatchInput{
		BatchMonth:  "December-2026",
		PaymentDate: "2026-12-15",
		ShipmentIDs: []string{"ship-b-1", "ship-b-3"},
	})
	if err != nil {
		t.Fatalf("create batch2: %v", err)
	}
	if _, err := svc.ConfirmPayment(models.ConfirmPaymentInput{
		PaymentID:       batch2.Vouchers[0].ID,
		ReferenceNumber: "UTR-B2-CONF",
		ExchangeRate:    0.062,
	}); err != nil {
		t.Fatalf("confirm voucher in batch2: %v", err)
	}
	if _, err := svc.CancelApprovalBatch(batch2.ID, "Should fail"); err == nil {
		t.Fatalf("expected CancelApprovalBatch to fail when a voucher is already PROCESSED")
	}
}

func TestPaymentFiltersCurrencyDateStatusAndRegister(t *testing.T) {
	svc, mgr := setupTestService(t)
	defer mgr.Close()

	var supID string
	_ = mgr.DB().QueryRow(`SELECT id FROM suppliers LIMIT 1`).Scan(&supID)
	seedTestInvoiceAndShipment(t, mgr, "ship-flt-usd", "inv-flt-usd", supID, "INV-FLT-USD", "2026-10-01", "USD", 1000, "")
	seedTestInvoiceAndShipment(t, mgr, "ship-flt-eur", "inv-flt-eur", supID, "INV-FLT-EUR", "2026-11-01", "EURO", 2000, "")
	seedTestInvoiceAndShipment(t, mgr, "ship-flt-krw", "inv-flt-krw", supID, "INV-FLT-KRW", "2026-12-01", "KRW", 500000, "")

	_, _ = svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-10-05", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 85.0, TotalAmount: 1000, ReferenceNumber: "UTR-FLT-1",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-flt-usd", GrossAmount: 1000}},
	})
	_, _ = svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-10", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "EUR", ExchangeRate: 92.0, TotalAmount: 2000, ReferenceNumber: "UTR-FLT-2",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-flt-eur", GrossAmount: 2000}},
	})
	_, _ = svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-12-01", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "KRW", ExchangeRate: 1.0, TotalAmount: 500000, Status: "DRAFT",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-flt-krw", GrossAmount: 500000}},
	})

	eurPage, err := svc.ListPayments(models.PaymentPageRequest{Currency: "EUR", Page: 1, PageSize: 25})
	if err != nil || len(eurPage.Items) != 1 || eurPage.Items[0].Currency != "EUR" {
		t.Fatalf("expected 1 EUR payment, got %+v (err=%v)", eurPage.Items, err)
	}

	datePage, err := svc.ListPayments(models.PaymentPageRequest{StartDate: "2026-11-01", EndDate: "2026-11-30", Page: 1, PageSize: 25})
	if err != nil || len(datePage.Items) != 1 || datePage.Items[0].PaymentDate != "2026-11-10" {
		t.Fatalf("expected 1 Nov payment, got %+v (err=%v)", datePage.Items, err)
	}

	draftReg, err := svc.ListAllPaymentsForRegister(models.PaymentPageRequest{Status: "DRAFT"})
	if err != nil || len(draftReg) != 1 || draftReg[0].Currency != "KRW" {
		t.Fatalf("expected 1 DRAFT KRW payment in register, got %+v (err=%v)", draftReg, err)
	}
}

func TestPaymentAttachmentsUploadListReadDelete(t *testing.T) {
	svc, mgr := setupTestService(t)
	defer mgr.Close()

	attRoot := t.TempDir()
	svc.SetAttachmentsDir(attRoot)

	var supID string
	_ = mgr.DB().QueryRow(`SELECT id FROM suppliers LIMIT 1`).Scan(&supID)
	seedTestInvoiceAndShipment(t, mgr, "ship-att-1", "inv-att-1", supID, "INV-ATT-1", "2026-11-01", "USD", 500, "")
	pay, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-11-10", SupplierID: supID, PaymentType: "SINGLE_INVOICE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 85.0, TotalAmount: 500, ReferenceNumber: "UTR-ATT-1",
		Allocations: []models.PaymentAllocationInput{{InvoiceID: "inv-att-1", GrossAmount: 500}},
	})
	if err != nil {
		t.Fatalf("create payment: %v", err)
	}

	payload := []byte("%PDF-1.4 sample form 145/146 content")
	b64 := "data:application/pdf;base64," + base64.StdEncoding.EncodeToString(payload)
	att, err := svc.SavePaymentAttachmentBase64(pay.ID, "FORM_145_146", "form_145.pdf", "application/pdf", b64)
	if err != nil {
		t.Fatalf("SavePaymentAttachmentBase64: %v", err)
	}
	if att.DocType != "FORM_145_146" || att.FileName != "form_145.pdf" {
		t.Fatalf("unexpected attachment metadata: %+v", att)
	}

	list, err := svc.ListPaymentAttachments(pay.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("expected 1 attachment, got %+v (err=%v)", list, err)
	}

	readB64, err := svc.ReadPaymentAttachmentBase64(att.ID)
	if err != nil {
		t.Fatalf("ReadPaymentAttachmentBase64: %v", err)
	}
	decoded, _ := base64.StdEncoding.DecodeString(readB64)
	if string(decoded) != string(payload) {
		t.Fatalf("expected decoded bytes %q, got %q", string(payload), string(decoded))
	}

	fullPath := filepath.Join(attRoot, att.FilePath)
	if err := svc.DeletePaymentAttachment(att.ID); err != nil {
		t.Fatalf("DeletePaymentAttachment: %v", err)
	}
	if _, statErr := os.Stat(fullPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected attachment file %s to be removed from disk", fullPath)
	}
	listAfter, _ := svc.ListPaymentAttachments(pay.ID)
	if len(listAfter) != 0 {
		t.Fatalf("expected 0 attachments after delete, got %d", len(listAfter))
	}
}

func TestListInvoicePaymentCandidates_ExcludesSamplesAndCancelled(t *testing.T) {
	svc, mgr := setupTestService(t)
	defer mgr.Close()
	db := mgr.DB()

	var supID string
	if err := db.QueryRow(`SELECT id FROM suppliers LIMIT 1`).Scan(&supID); err != nil {
		t.Fatalf("query supplier: %v", err)
	}

	insertShipInv := func(shipID, invID, invNo, goodsCat, status string, excl any, val float64) {
		t.Helper()
		if _, err := db.Exec(`
			INSERT INTO shipments (
				id, supplier_id, invoice_number, invoice_date, goods_category,
				invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type,
				status, payment_report_excluded
			) VALUES (?, ?, ?, '2026-11-01', ?, ?, 'USD', 'FOB', 'SEA', 'STANDARD', ?, ?)`,
			shipID, supID, invNo, goodsCat, val, status, excl,
		); err != nil {
			t.Fatalf("insert shipment %s: %v", shipID, err)
		}
		if _, err := db.Exec(`
			INSERT INTO invoices (id, shipment_id, status, line_total_decimals, invoice_total_decimals)
			VALUES (?, ?, 'FINALIZED', 2, 2)`, invID, shipID,
		); err != nil {
			t.Fatalf("insert invoice %s: %v", invID, err)
		}
	}

	// 1. Normal commercial -> included
	insertShipInv("ship-ex-1", "inv-ex-1", "INV-EX-NORMAL", "Parts", "delivered", nil, 1000)
	// 2. Default sample (NULL) -> excluded by default, flagged when includeExcluded=true
	insertShipInv("ship-ex-2", "inv-ex-2", "INV-EX-SAMPLE", "Sample", "delivered", nil, 250)
	// 3. Paid sample override (0) -> included by default
	insertShipInv("ship-ex-3", "inv-ex-3", "INV-EX-PAID-SMP", "Sample", "delivered", 0, 300)
	// 4. Manually excluded (1) -> excluded by default, flagged when includeExcluded=true
	insertShipInv("ship-ex-4", "inv-ex-4", "INV-EX-MANUAL", "Parts", "delivered", 1, 400)
	// 5. Cancelled -> always excluded
	insertShipInv("ship-ex-5", "inv-ex-5", "INV-EX-CANCEL", "Parts", "cancelled", nil, 500)

	// Default list (excludes Sample, manual excluded, cancelled)
	defCands, err := svc.ListInvoicePaymentCandidates(supID)
	if err != nil {
		t.Fatalf("ListInvoicePaymentCandidates: %v", err)
	}
	defMap := make(map[string]models.InvoicePaymentCandidate, len(defCands))
	for _, c := range defCands {
		defMap[c.InvoiceNumber] = c
	}
	if len(defCands) != 2 {
		t.Fatalf("expected 2 default candidates (normal + paid sample override), got %d: %+v", len(defCands), defCands)
	}
	if _, ok := defMap["INV-EX-NORMAL"]; !ok {
		t.Fatalf("expected INV-EX-NORMAL in default candidates")
	}
	if paidSmp, ok := defMap["INV-EX-PAID-SMP"]; !ok || paidSmp.IsPaymentExcluded || paidSmp.GoodsCategory != "Sample" {
		t.Fatalf("expected INV-EX-PAID-SMP included with IsPaymentExcluded=false and GoodsCategory=Sample, got %+v", paidSmp)
	}

	// includeExcluded=true list (includes sample + manual, still excludes cancelled)
	allCands, err := svc.ListInvoicePaymentCandidatesWithOptions(supID, true)
	if err != nil {
		t.Fatalf("ListInvoicePaymentCandidatesWithOptions(true): %v", err)
	}
	allMap := make(map[string]models.InvoicePaymentCandidate, len(allCands))
	for _, c := range allCands {
		allMap[c.InvoiceNumber] = c
	}
	if len(allCands) != 4 {
		t.Fatalf("expected 4 candidates with includeExcluded=true (cancelled excluded), got %d: %+v", len(allCands), allCands)
	}
	if smp := allMap["INV-EX-SAMPLE"]; !smp.IsPaymentExcluded || smp.ExclusionReason != "Category: Sample" {
		t.Fatalf("expected INV-EX-SAMPLE flagged Category: Sample, got %+v", smp)
	}
	if man := allMap["INV-EX-MANUAL"]; !man.IsPaymentExcluded || man.ExclusionReason != "Manually excluded" {
		t.Fatalf("expected INV-EX-MANUAL flagged Manually excluded, got %+v", man)
	}
	if _, ok := allMap["INV-EX-CANCEL"]; ok {
		t.Fatalf("expected cancelled shipment INV-EX-CANCEL to always be excluded")
	}

	// Custom app_settings category list ("Prototype") should be respected dynamically
	insertShipInv("ship-ex-6", "inv-ex-6", "INV-EX-PROTO", "Prototype", "delivered", nil, 600)
	if _, err := db.Exec(`
		INSERT INTO app_settings (key, value, updated_at)
		VALUES ('monthly_import_excluded_categories', '["Prototype"]', CURRENT_TIMESTAMP)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`); err != nil {
		t.Fatalf("set custom excluded categories: %v", err)
	}
	customCands, err := svc.ListInvoicePaymentCandidates(supID)
	if err != nil {
		t.Fatalf("ListInvoicePaymentCandidates after custom categories: %v", err)
	}
	for _, c := range customCands {
		if c.InvoiceNumber == "INV-EX-PROTO" {
			t.Fatalf("expected INV-EX-PROTO to be excluded by custom category setting")
		}
	}
	customAll, err := svc.ListInvoicePaymentCandidatesWithOptions(supID, true)
	if err != nil {
		t.Fatalf("ListInvoicePaymentCandidatesWithOptions after custom categories: %v", err)
	}
	foundProtoFlagged := false
	for _, c := range customAll {
		if c.InvoiceNumber == "INV-EX-PROTO" {
			foundProtoFlagged = c.IsPaymentExcluded && c.ExclusionReason == "Category: Prototype"
		}
	}
	if !foundProtoFlagged {
		t.Fatalf("expected INV-EX-PROTO flagged 'Category: Prototype' when includeExcluded=true")
	}
}
