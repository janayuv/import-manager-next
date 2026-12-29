package payment_po_test

import (
	"math"
	"testing"
	"time"

	"github.com/janayuv/import-manager-next/backend/models"
)

func TestRealizedForexGainAndLossCalculation(t *testing.T) {
	svc, mgr := setupTestService(t)
	defer mgr.Close()
	db := mgr.DB()

	var supID string
	if err := db.QueryRow(`SELECT id FROM suppliers LIMIT 1`).Scan(&supID); err != nil {
		t.Fatalf("query supplier: %v", err)
	}

	// Seed 3 shipments + invoices: SHP-FX-1 & SHP-FX-2 have BOE exchangeRate 84.0; SHP-FX-3 has no BOE calc
	stmts := []string{
		`INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount, duty_paid)
		 VALUES ('BOE-FX-1', 'BE-FX-001', '2026-10-05', 'INMAA4', 84000, 0, 0)`,
		`INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount, duty_paid)
		 VALUES ('BOE-FX-2', 'BE-FX-002', '2026-10-06', 'INMAA4', 84000, 0, 0)`,

		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status, boe_id)
		 VALUES ('SHP-FX-1', '` + supID + `', 'INV-FX-001', '2026-10-01', 'Parts', 1000, 'USD', 'FOB', 'SEA', 'STANDARD', 'delivered', 'BOE-FX-1')`,
		`INSERT INTO invoices (id, shipment_id, status)
		 VALUES ('INV-FX-1', 'SHP-FX-1', 'UNPAID')`,
		`INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json, created_at)
		 VALUES ('CALC-FX-1', 'SHP-FX-1', 'BOE-FX-1', 'Sup', 'INV-FX-001', 'Final', '{"exchangeRate":84.0}', '{}', '{"exchangeRate":84.0}', '2026-10-05 10:00:00')`,

		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status, boe_id)
		 VALUES ('SHP-FX-2', '` + supID + `', 'INV-FX-002', '2026-10-02', 'Parts', 1000, 'USD', 'FOB', 'SEA', 'STANDARD', 'delivered', 'BOE-FX-2')`,
		`INSERT INTO invoices (id, shipment_id, status)
		 VALUES ('INV-FX-2', 'SHP-FX-2', 'UNPAID')`,
		`INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json, created_at)
		 VALUES ('CALC-FX-2', 'SHP-FX-2', 'BOE-FX-2', 'Sup', 'INV-FX-002', 'Final', '{"exchangeRate":84.0}', '{}', '{"exchangeRate":84.0}', '2026-10-06 10:00:00')`,

		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status)
		 VALUES ('SHP-FX-3', '` + supID + `', 'INV-FX-003', '2026-10-03', 'Parts', 500, 'USD', 'FOB', 'SEA', 'STANDARD', 'docs-rcvd')`,
		`INSERT INTO invoices (id, shipment_id, status)
		 VALUES ('INV-FX-3', 'SHP-FX-3', 'UNPAID')`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("seed failed (%s): %v", s, err)
		}
	}

	// Payment 1 at 83.0 -> Gain of (84.0 - 83.0) * 1000 = +1000.00 INR
	p1, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate:     "2026-10-20",
		SupplierID:      supID,
		PaymentType:     "SINGLE_INVOICE",
		PaymentMode:     "TT",
		Currency:        "USD",
		ExchangeRate:    83.0,
		TotalAmount:     1000,
		Status:          "PROCESSED",
		ReferenceNumber: "UTR-FX-GAIN",
		Allocations: []models.PaymentAllocationInput{{
			InvoiceID:   "INV-FX-1",
			ShipmentID:  "SHP-FX-1",
			GrossAmount: 1000,
		}},
	})
	if err != nil {
		t.Fatalf("create gain payment: %v", err)
	}

	a1, err := svc.GetPaymentForexAnalysis(p1.ID)
	if err != nil {
		t.Fatalf("GetPaymentForexAnalysis(p1): %v", err)
	}
	if math.Abs(a1.NetForexDiff-1000.0) > 0.01 || math.Abs(a1.GainINR-1000.0) > 0.01 {
		t.Fatalf("expected +1000.00 Gain, got NetForexDiff=%.2f Gain=%.2f", a1.NetForexDiff, a1.GainINR)
	}

	// Payment 2 at 85.5 -> Loss of (84.0 - 85.5) * 1000 = -1500.00 INR
	p2, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate:     "2026-10-21",
		SupplierID:      supID,
		PaymentType:     "SINGLE_INVOICE",
		PaymentMode:     "TT",
		Currency:        "USD",
		ExchangeRate:    85.5,
		TotalAmount:     1000,
		Status:          "PROCESSED",
		ReferenceNumber: "UTR-FX-LOSS",
		Allocations: []models.PaymentAllocationInput{{
			InvoiceID:   "INV-FX-2",
			ShipmentID:  "SHP-FX-2",
			GrossAmount: 1000,
		}},
	})
	if err != nil {
		t.Fatalf("create loss payment: %v", err)
	}

	a2, err := svc.GetPaymentForexAnalysis(p2.ID)
	if err != nil {
		t.Fatalf("GetPaymentForexAnalysis(p2): %v", err)
	}
	if math.Abs(a2.NetForexDiff-(-1500.0)) > 0.01 || math.Abs(a2.LossINR-1500.0) > 0.01 {
		t.Fatalf("expected -1500.00 Loss, got NetForexDiff=%.2f Loss=%.2f", a2.NetForexDiff, a2.LossINR)
	}

	// Payment 3 with no BOE calculation -> MissingBOERateCount == 1
	p3, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate:     "2026-10-22",
		SupplierID:      supID,
		PaymentType:     "SINGLE_INVOICE",
		PaymentMode:     "TT",
		Currency:        "USD",
		ExchangeRate:    85.0,
		TotalAmount:     500,
		Status:          "PROCESSED",
		ReferenceNumber: "UTR-FX-NOBOE",
		Allocations: []models.PaymentAllocationInput{{
			InvoiceID:   "INV-FX-3",
			ShipmentID:  "SHP-FX-3",
			GrossAmount: 500,
		}},
	})
	if err != nil {
		t.Fatalf("create noboe payment: %v", err)
	}

	a3, err := svc.GetPaymentForexAnalysis(p3.ID)
	if err != nil {
		t.Fatalf("GetPaymentForexAnalysis(p3): %v", err)
	}
	if a3.MissingBOERateCount != 1 || a3.Allocations[0].Status != "NO_BOE_RATE" {
		t.Fatalf("expected NO_BOE_RATE, got missing=%d status=%s", a3.MissingBOERateCount, a3.Allocations[0].Status)
	}

	rep, err := svc.GetForexGainLossReport(models.PaymentPageRequest{Page: 1, PageSize: 50})
	if err != nil {
		t.Fatalf("GetForexGainLossReport: %v", err)
	}
	if rep.VoucherCount != 3 || rep.MissingBOERateCount != 1 {
		t.Fatalf("expected 3 vouchers and 1 missing BOE rate, got %+v", rep)
	}
	if math.Abs(rep.TotalGainINR-1000.0) > 0.01 || math.Abs(rep.TotalLossINR-1500.0) > 0.01 || math.Abs(rep.NetForexDiff-(-500.0)) > 0.01 {
		t.Fatalf("unexpected report totals: %+v", rep)
	}
}

func TestFEMAContractDueDateAndBankExtensionAging(t *testing.T) {
	svc, mgr := setupTestService(t)
	defer mgr.Close()
	db := mgr.DB()

	var supID string
	if err := db.QueryRow(`SELECT id FROM suppliers LIMIT 1`).Scan(&supID); err != nil {
		t.Fatalf("query supplier: %v", err)
	}

	today := time.Now().UTC()
	overdueDate := today.AddDate(0, 0, -10).Format("2006-01-02")
	dueSoonDate := today.AddDate(0, 0, 7).Format("2006-01-02")
	onTrackDate := today.AddDate(0, 0, 45).Format("2006-01-02")
	invDate := today.AddDate(0, 0, -40).Format("2006-01-02")

	stmts := []string{
		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status, contract_due_date)
		 VALUES ('SHP-FEMA-1', '` + supID + `', 'INV-FEMA-OVERDUE', '` + invDate + `', 'Parts', 2000, 'USD', 'FOB', 'SEA', 'STANDARD', 'delivered', '` + overdueDate + `')`,
		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status, contract_due_date)
		 VALUES ('SHP-FEMA-2', '` + supID + `', 'INV-FEMA-SOON', '` + invDate + `', 'Parts', 1500, 'USD', 'FOB', 'SEA', 'STANDARD', 'delivered', '` + dueSoonDate + `')`,
		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status, contract_due_date)
		 VALUES ('SHP-FEMA-3', '` + supID + `', 'INV-FEMA-TRACK', '` + invDate + `', 'Parts', 1000, 'USD', 'FOB', 'SEA', 'STANDARD', 'delivered', '` + onTrackDate + `')`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("seed shipment failed: %v", err)
		}
	}

	// Also create a PO + processed advance payment to verify OpenAdvances
	po, err := svc.CreatePurchaseOrder(models.PurchaseOrderInput{
		PONumber:           "PO-FEMA-ADV-1",
		PODate:             invDate,
		SupplierID:         supID,
		Currency:           "USD",
		ExchangeRate:       84.0,
		Incoterm:           "FOB",
		PaymentTermsPreset: "100_ADVANCE",
		Status:             "CONFIRMED",
		LineItems: []models.POLineItemInput{{
			PartNumber:      "P-1",
			ItemDescription: "Part 1",
			Quantity:        10,
			Unit:            "PCS",
			UnitPrice:       100,
		}},
	})
	if err != nil {
		t.Fatalf("create PO: %v", err)
	}
	if _, err := svc.CreatePayment(models.PaymentInput{
		PaymentDate:     invDate,
		SupplierID:      supID,
		PaymentType:     "PO_ADVANCE",
		PaymentMode:     "TT",
		Currency:        "USD",
		ExchangeRate:    84.0,
		TotalAmount:     1000,
		Status:          "PROCESSED",
		BankName:        "Shinhan Bank",
		ReferenceNumber: "UTR-FEMA-ADV",
		Allocations: []models.PaymentAllocationInput{{
			POID:        po.ID,
			GrossAmount: 1000,
		}},
	}); err != nil {
		t.Fatalf("create PO advance payment: %v", err)
	}

	rep, err := svc.GetFEMAPaymentAgingMonitor()
	if err != nil {
		t.Fatalf("GetFEMAPaymentAgingMonitor: %v", err)
	}
	if rep.OverdueInvoiceCount != 1 || rep.DueSoonInvoiceCount != 1 || rep.OnTrackInvoiceCount != 1 {
		t.Fatalf("expected 1/1/1 buckets, got overdue=%d soon=%d track=%d", rep.OverdueInvoiceCount, rep.DueSoonInvoiceCount, rep.OnTrackInvoiceCount)
	}
	if rep.OpenAdvanceCount != 1 || rep.OpenAdvances[0].PONumber != "PO-FEMA-ADV-1" {
		t.Fatalf("expected 1 open advance for PO-FEMA-ADV-1, got %+v", rep.OpenAdvances)
	}

	// Record AD bank extension on SHP-FEMA-1 -> moves from OVERDUE to ON_TRACK
	if err := svc.UpdateShipmentContractDueDate(models.UpdateShipmentDueDateInput{
		ShipmentID:           "SHP-FEMA-1",
		ContractDueDate:      overdueDate,
		BankExtendedDueDate:  onTrackDate,
		FEMAExtensionRemarks: "Shinhan Bank extension EXT-01",
	}); err != nil {
		t.Fatalf("UpdateShipmentContractDueDate: %v", err)
	}

	rep2, err := svc.GetFEMAPaymentAgingMonitor()
	if err != nil {
		t.Fatalf("GetFEMAPaymentAgingMonitor after extension: %v", err)
	}
	if rep2.OverdueInvoiceCount != 0 || rep2.OnTrackInvoiceCount != 2 {
		t.Fatalf("expected 0 overdue and 2 on-track after AD bank extension, got overdue=%d track=%d", rep2.OverdueInvoiceCount, rep2.OnTrackInvoiceCount)
	}
	foundExtended := false
	for _, inv := range rep2.Invoices {
		if inv.ShipmentID == "SHP-FEMA-1" {
			foundExtended = true
			if inv.DueDateSource != "BANK_EXTENSION" || inv.AgingBucket != "ON_TRACK" {
				t.Fatalf("expected BANK_EXTENSION / ON_TRACK for SHP-FEMA-1, got %+v", inv)
			}
		}
	}
	if !foundExtended {
		t.Fatalf("SHP-FEMA-1 not found in report after extension")
	}
}

func TestFEMAAgingMonitor_ExcludesSamplesAndManualExclusions(t *testing.T) {
	svc, mgr := setupTestService(t)
	defer mgr.Close()
	db := mgr.DB()

	var supID string
	if err := db.QueryRow(`SELECT id FROM suppliers LIMIT 1`).Scan(&supID); err != nil {
		t.Fatalf("query supplier: %v", err)
	}

	today := time.Now().UTC()
	overdueDate := today.AddDate(0, 0, -15).Format("2006-01-02")
	onTrackDate := today.AddDate(0, 0, 30).Format("2006-01-02")
	invDate := today.AddDate(0, 0, -45).Format("2006-01-02")

	insertShip := func(id, invNo, cat string, excl any, dueDate string) {
		t.Helper()
		if _, err := db.Exec(`
			INSERT INTO shipments (
				id, supplier_id, invoice_number, invoice_date, goods_category,
				invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type,
				status, contract_due_date, payment_report_excluded
			) VALUES (?, ?, ?, ?, ?, 1200, 'USD', 'FOB', 'SEA', 'STANDARD', 'delivered', ?, ?)`,
			id, supID, invNo, invDate, cat, dueDate, excl,
		); err != nil {
			t.Fatalf("insert shipment %s: %v", id, err)
		}
	}

	insertShip("SHP-FS-1", "INV-FS-NORMAL", "Parts", nil, overdueDate)
	insertShip("SHP-FS-2", "INV-FS-SAMPLE", "Sample", nil, overdueDate)
	insertShip("SHP-FS-3", "INV-FS-FOC", "FOC", nil, overdueDate)
	insertShip("SHP-FS-4", "INV-FS-MANUAL", "Parts", 1, overdueDate)
	insertShip("SHP-FS-5", "INV-FS-PAID-SMP", "Sample", 0, onTrackDate)

	rep, err := svc.GetFEMAPaymentAgingMonitor()
	if err != nil {
		t.Fatalf("GetFEMAPaymentAgingMonitor: %v", err)
	}
	if rep.OverdueInvoiceCount != 1 || rep.DueSoonInvoiceCount != 0 || rep.OnTrackInvoiceCount != 1 {
		t.Fatalf("expected 1 overdue (normal) and 1 on-track (paid sample override), got overdue=%d soon=%d track=%d invoices=%+v",
			rep.OverdueInvoiceCount, rep.DueSoonInvoiceCount, rep.OnTrackInvoiceCount, rep.Invoices)
	}
	seen := make(map[string]bool)
	for _, inv := range rep.Invoices {
		seen[inv.InvoiceNumber] = true
	}
	if !seen["INV-FS-NORMAL"] || !seen["INV-FS-PAID-SMP"] {
		t.Fatalf("expected INV-FS-NORMAL and INV-FS-PAID-SMP in FEMA aging, got %+v", seen)
	}
	if seen["INV-FS-SAMPLE"] || seen["INV-FS-FOC"] || seen["INV-FS-MANUAL"] {
		t.Fatalf("expected sample/FOC/manual excluded shipments to be omitted from FEMA aging, got %+v", seen)
	}
}
