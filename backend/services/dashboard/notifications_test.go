package dashboard_test

import (
	"testing"
	"time"

	"github.com/janayuv/import-manager-next/backend/models"
)

func findFeedItem(items []models.NotificationFeedItem, id string) (models.NotificationFeedItem, bool) {
	for _, it := range items {
		if it.ID == id {
			return it, true
		}
	}
	return models.NotificationFeedItem{}, false
}

func TestGetNotificationFeedPermissionsAndAlerts(t *testing.T) {
	rt := setupDashEnv(t)
	db := rt.DB.DB()

	// 1. Fresh DB for admin has BACKUP_HEALTH critical alert; read-only viewer sees 0 items.
	adminFeed, err := rt.Dashboard.GetNotificationFeed()
	if err != nil {
		t.Fatalf("admin GetNotificationFeed failed: %v", err)
	}
	if bItem, ok := findFeedItem(adminFeed.Items, "BACKUP_HEALTH"); !ok || bItem.Severity != "critical" {
		t.Fatalf("expected BACKUP_HEALTH critical on fresh DB, got %+v", adminFeed.Items)
	}

	// Seed a shipment, RoDTEP scrip, Gmail proposal, and Tally logs while admin is signed in.
	sup, err := rt.Suppliers.Create(models.SupplierInput{SupplierName: "Bosch GmbH", Country: "Germany", IsActive: true})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}
	pastETA := time.Now().AddDate(0, 0, -4).Format("2006-01-02")
	sh1, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-ETA-1", InvoiceDate: "2026-04-01",
		GoodsCategory: "Machinery", InvoiceValue: 1000, InvoiceCurrency: "EUR", Incoterm: "CIF",
		ETA: pastETA, Status: "in-transit",
	})
	if err != nil {
		t.Fatalf("create sh1: %v", err)
	}
	sh2, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-DEL-2", InvoiceDate: "2026-04-02",
		GoodsCategory: "Machinery", InvoiceValue: 500, InvoiceCurrency: "EUR", Incoterm: "CIF",
		Status: "delivered", FactoryDeliveryDate: "2026-04-10",
	})
	if err != nil {
		t.Fatalf("create sh2: %v", err)
	}

	// Insert RoDTEP scrip expiring in 3 days (critical)
	exp3d := time.Now().AddDate(0, 0, 3).Format("2006-01-02")
	if _, err := db.Exec(`
		INSERT INTO rodtep_scrips (
			id, scrip_number, scrip_port_code, acquisition_type, issue_date, expiry_date,
			original_value_paise, opening_balance_paise, confirmed_balance_paise, pending_allocated_paise, status
		) VALUES ('sc-1', 'ROD-001', 'INMAA1', 'DIRECT_GENERATION', '2026-01-01', ?, 100000, 100000, 100000, 0, 'ACTIVE')`,
		exp3d,
	); err != nil {
		t.Fatalf("insert rodtep scrip: %v", err)
	}

	// Insert Gmail email + pending proposal
	if _, err := db.Exec(`INSERT INTO gmail_agent_emails (id, gmail_message_id, gmail_thread_id, subject, from_header, processing_status) VALUES ('em-1', 'gm-1', 'th-1', 'Pre-alert', 'a@b.com', 'PROCESSED')`); err != nil {
		t.Fatalf("insert gmail email: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO gmail_agent_proposals (id, email_id, proposal_action, doc_category, extracted_json, approval_status) VALUES ('pr-1', 'em-1', 'CREATE_SHIPMENT', 'PRE_ALERT', '{}', 'PENDING_REVIEW')`); err != nil {
		t.Fatalf("insert gmail proposal: %v", err)
	}

	// Tally priority ranking:
	// - sh1 BOE_DUTY has FAILED then PUSHED -> should NOT alert
	// - sh2 PURCHASE_INVOICE has FAILED only -> SHOULD alert
	if _, err := db.Exec(`
		INSERT INTO tally_voucher_logs (id, shipment_id, entry_kind, voucher_type, voucher_date, total_amount_inr, primary_ref_no, narration, remote_id, request_xml, status, pushed_by, pushed_at)
		VALUES
			('tv-1', ?, 'BOE', 'Journal', '2026-04-01', 1000, 'REF1', 'n', 'rem-1', '<xml/>', 'FAILED', 'admin', '2026-04-01T10:00:00Z'),
			('tv-2', ?, 'BOE', 'Journal', '2026-04-01', 1000, 'REF1', 'n', 'rem-1', '<xml/>', 'PUSHED', 'admin', '2026-04-01T11:00:00Z'),
			('tv-3', ?, 'INVOICE', 'Purchase', '2026-04-02', 2000, 'REF2', 'n', 'rem-2', '<xml/>', 'FAILED', 'admin', '2026-04-02T10:00:00Z')`,
		sh1.ID, sh1.ID, sh2.ID,
	); err != nil {
		t.Fatalf("insert tally voucher logs: %v", err)
	}

	// Tally expense & payment failures (plus cancelled payment that must be ignored)
	sp, _ := rt.Expenses.CreateServiceProvider(models.ServiceProviderInput{Name: "DHL"})
	if _, err := db.Exec(`
		INSERT INTO expense_invoices (id, shipment_id, service_provider_id, invoice_no, invoice_date, total_amount)
		VALUES ('ei-1', ?, ?, 'DHL-1', '2026-04-12', 500)`, sh1.ID, sp.ID,
	); err != nil {
		t.Fatalf("insert expense invoice: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO tally_expense_logs (id, expense_invoice_id, shipment_id, entry_kind, voucher_type, voucher_date, total_amount_inr, primary_ref_no, vendor_ref_no, narration, remote_id, request_xml, status, pushed_by, pushed_at)
		VALUES ('te-1', 'ei-1', ?, 'EXPENSE_BILL', 'Journal', '2026-04-12', 500, 'DHL-1', 'DHL-1', 'n', 'rem-e1', '<xml/>', 'INCIDENT', 'admin', '2026-04-12T10:00:00Z')`,
		sh1.ID,
	); err != nil {
		t.Fatalf("insert tally expense log: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO payments (id, voucher_number, payment_date, supplier_id, payment_type, currency, total_amount, status)
		VALUES
			('pay-active', 'PAY-1', '2026-04-12', ?, 'PO_ADVANCE', 'EUR', 100, 'PROCESSED'),
			('pay-cancel', 'PAY-2', '2026-04-12', ?, 'PO_ADVANCE', 'EUR', 100, 'CANCELLED')`,
		sup.ID, sup.ID,
	); err != nil {
		t.Fatalf("insert payments: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO tally_payment_logs (id, payment_id, voucher_type, voucher_date, total_amount_inr, primary_ref_no, narration, remote_id, request_xml, status, pushed_by, pushed_at)
		VALUES
			('tp-1', 'pay-active', 'Payment', '2026-04-12', 9000, 'PAY-1', 'n', 'rem-p1', '<xml/>', 'UNKNOWN', 'admin', '2026-04-12T10:00:00Z'),
			('tp-2', 'pay-cancel', 'Payment', '2026-04-12', 9000, 'PAY-2', 'n', 'rem-p2', '<xml/>', 'FAILED', 'admin', '2026-04-12T10:00:00Z')`,
	); err != nil {
		t.Fatalf("insert tally payment logs: %v", err)
	}

	// Operational stability alert + SLA breach
	if _, err := db.Exec(`
		INSERT INTO automation_stability_alert (id, alert_type, severity, rule_id, version_id, message, details_json, created_at, acknowledged)
		VALUES ('alert-1', 'CANARY_FAILURE_THRESHOLD_EXCEEDED', 'critical', 'r1', 'v1', 'Failure rate spiked', '{}', '2026-04-12 10:00:00', 0)`); err != nil {
		t.Fatalf("insert automation stability alert: %v", err)
	}

	// Verified backup with SQLite timestamp + failed cloud upload -> warning
	nowSQLite := time.Now().UTC().Format("2006-01-02 15:04:05")
	if _, err := db.Exec(`
		INSERT INTO backups (filename, path, sha256, status, cloud_status, created_at)
		VALUES ('b1.imbk', 'b1.imbk', 'abc', 'completed', 'failed', ?)`, nowSQLite,
	); err != nil {
		t.Fatalf("insert backup: %v", err)
	}

	feed, err := rt.Dashboard.GetNotificationFeed()
	if err != nil {
		t.Fatalf("GetNotificationFeed failed: %v", err)
	}

	assertItem := func(id, wantSev, wantTarget string, wantCount int) {
		t.Helper()
		it, ok := findFeedItem(feed.Items, id)
		if !ok {
			t.Fatalf("missing expected feed item %q", id)
		}
		if it.Severity != wantSev || it.NavigationTarget != wantTarget || it.Count != wantCount {
			t.Fatalf("item %q mismatch: got sev=%q target=%q count=%d; want sev=%q target=%q count=%d",
				id, it.Severity, it.NavigationTarget, it.Count, wantSev, wantTarget, wantCount)
		}
	}

	assertItem("OVERDUE_ETA", "critical", "/transit-shipments", 1)
	assertItem("TALLY_VOUCHER_ISSUE", "critical", "/tally-push", 1)
	assertItem("TALLY_EXPENSE_ISSUE", "critical", "/tally-expenses", 1)
	assertItem("TALLY_PAYMENT_ISSUE", "critical", "/payments", 1)
	assertItem("RODTEP_EXPIRING_SOON", "critical", "/rodtep", 1)
	assertItem("GMAIL_PENDING_PROPOSALS", "info", "/gmail-agent", 1)
	assertItem("MISSING_BOE", "warning", "/boe-entry", 2)
	assertItem("DELIVERED_MISSING_EXPENSE", "warning", "/expenses", 1)
	assertItem("BACKUP_HEALTH", "warning", "/database", 1)

	opItem, ok := findFeedItem(feed.Items, "OP_ALERT:alert-1")
	if !ok || !opItem.Acknowledgeable || opItem.AlertID != "alert-1" || opItem.NavigationTarget != "/admin/automation-rules" {
		t.Fatalf("unexpected operational alert item: %+v (ok=%v)", opItem, ok)
	}

	// Verify critical items are sorted before warning and info items
	lastRank := -1
	for _, it := range feed.Items {
		r := 2
		if it.Severity == "critical" {
			r = 0
		} else if it.Severity == "warning" {
			r = 1
		}
		if r < lastRank {
			t.Fatalf("feed items not sorted by severity: %+v", feed.Items)
		}
		lastRank = r
	}

	// Verify read-only viewer role: Missing BOE routes to /boe, backup is omitted, and operational alerts are view-only (Acknowledgeable=false).
	if _, err := db.Exec(`UPDATE user_roles SET role = 'viewer', permissions = '[]' WHERE user_id = 'admin'`); err != nil {
		t.Fatalf("downgrade admin role to viewer: %v", err)
	}
	_ = rt.Security.Logout()
	if _, err := rt.Security.Authenticate("admin", "StrongPass1!", false); err != nil {
		t.Fatalf("re-authenticate as viewer: %v", err)
	}
	viewerFeed, err := rt.Dashboard.GetNotificationFeed()
	if err != nil {
		t.Fatalf("viewer GetNotificationFeed failed: %v", err)
	}
	if _, ok := findFeedItem(viewerFeed.Items, "BACKUP_HEALTH"); ok {
		t.Fatalf("expected BACKUP_HEALTH to be omitted for viewer")
	}
	if opViewer, ok := findFeedItem(viewerFeed.Items, "OP_ALERT:alert-1"); !ok || opViewer.Acknowledgeable {
		t.Fatalf("expected OP_ALERT:alert-1 to be view-only (Acknowledgeable=false) for viewer, got %+v (ok=%v)", opViewer, ok)
	}
	if boeItem, ok := findFeedItem(viewerFeed.Items, "MISSING_BOE"); !ok || boeItem.NavigationTarget != "/boe" {
		t.Fatalf("expected viewer MISSING_BOE to target /boe, got %+v", boeItem)
	}

	// Verify operator role: lacks backup.create and automation.view, has data.write so MISSING_BOE targets /boe-entry.
	if _, err := db.Exec(`UPDATE user_roles SET role = 'operator', permissions = '[]' WHERE user_id = 'admin'`); err != nil {
		t.Fatalf("switch role to operator: %v", err)
	}
	_ = rt.Security.Logout()
	if _, err := rt.Security.Authenticate("admin", "StrongPass1!", false); err != nil {
		t.Fatalf("re-authenticate as operator: %v", err)
	}
	opFeed, err := rt.Dashboard.GetNotificationFeed()
	if err != nil {
		t.Fatalf("operator GetNotificationFeed failed: %v", err)
	}
	if _, ok := findFeedItem(opFeed.Items, "BACKUP_HEALTH"); ok {
		t.Fatalf("expected BACKUP_HEALTH to be omitted for operator")
	}
	if _, ok := findFeedItem(opFeed.Items, "OP_ALERT:alert-1"); ok {
		t.Fatalf("expected OP_ALERT:alert-1 to be omitted for operator")
	}
	if boeOpItem, ok := findFeedItem(opFeed.Items, "MISSING_BOE"); !ok || boeOpItem.NavigationTarget != "/boe-entry" {
		t.Fatalf("expected operator MISSING_BOE to target /boe-entry, got %+v", boeOpItem)
	}
}
