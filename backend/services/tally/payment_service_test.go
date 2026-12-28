package tally_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/janayuv/import-manager-next/backend/models"
)

func seedPaymentForTallyTest(t *testing.T, env *testEnv, paymentID, voucherNo, status, payType string, totalAmt, fxRate, bankCharges, boeRate float64) {
	t.Helper()
	db := env.db

	// Map supplier + AD bank
	if _, err := env.svc.SaveMappings(models.TallyMappingsInput{
		SupplierMappings: []models.TallySupplierMappingInput{{
			SupplierID:      env.supplierID,
			TallyLedgerName: "Seoul Steel Co., Ltd.",
		}},
	}); err != nil {
		t.Fatalf("save supplier mapping: %v", err)
	}

	_, _ = db.Exec(`
		INSERT OR IGNORE INTO company_bank_accounts (
			id, bank_name, account_number, branch_name, ifsc_code, swift_code, ad_code,
			tally_ledger_name, supported_currencies, is_default, is_active, created_at, updated_at
		) VALUES (
			'BANK-TALLY-1', 'Shinhan Bank', '100200300', 'Chennai', 'SHBK0000001', 'SHBKINBB', '6390001',
			'Shinhan Bank - Current A/c', 'USD,EUR,KRW,INR', 1, 1, '2026-10-01T00:00:00Z', '2026-10-01T00:00:00Z'
		)`)

	// Update BOE calculation exchangeRate
	if boeRate > 0 {
		if _, err := db.Exec(`
			UPDATE boe_calculations
			SET form_values_json = ?, calculation_result_json = ?
			WHERE id = ?`,
			fmt.Sprintf(`{"exchangeRate":%.2f}`, boeRate),
			fmt.Sprintf(`{"exchangeRate":%.2f}`, boeRate),
			env.boeCalcID,
		); err != nil {
			t.Fatalf("update boe_calculations rate: %v", err)
		}
	}

	invID := "INV-TALLY-" + paymentID
	_, _ = db.Exec(`
		INSERT OR IGNORE INTO invoices (id, shipment_id, status)
		VALUES (?, ?, 'UNPAID')`,
		invID, env.shipmentID,
	)

	var inrEq any
	if fxRate > 0 && totalAmt > 0 {
		inrEq = totalAmt * fxRate
	}
	if _, err := db.Exec(`
		INSERT INTO payments (
			id, voucher_number, payment_date, supplier_id, payment_type, payment_mode,
			currency, exchange_rate, total_amount, inr_equivalent,
			bank_account_id, bank_name, bank_charges_amount, reference_number, status, created_by
		) VALUES (?, ?, '2026-10-25', ?, ?, 'TT', 'USD', ?, ?, ?, 'BANK-TALLY-1', 'Shinhan Bank', ?, 'UTR-TALLY-1', ?, 'admin')`,
		paymentID, voucherNo, env.supplierID, payType, fxRate, totalAmt, inrEq, bankCharges, status,
	); err != nil {
		t.Fatalf("insert payment %s: %v", paymentID, err)
	}

	if _, err := db.Exec(`
		INSERT INTO payment_allocations (
			id, payment_id, invoice_id, shipment_id, gross_amount, advance_adjusted, deductions, net_paid_amount
		) VALUES (?, ?, ?, ?, ?, 0.0, 0.0, ?)`,
		"ALLOC-"+paymentID, paymentID, invID, env.shipmentID, totalAmt, totalAmt,
	); err != nil {
		t.Fatalf("insert allocation %s: %v", paymentID, err)
	}
}

func TestPreviewAndExportPaymentVoucher_ForexGainAndBankCharges(t *testing.T) {
	env := setupTestEnv(t, "comp_tally_pay_1")
	// BOE rate 84.0 -> Booked 84,000 INR; Bank rate 83.0 -> Paid 83,000 INR => Forex Gain 1,000 INR; Bank Charges 500 INR
	seedPaymentForTallyTest(t, env, "PAY-TALLY-GAIN", "PAY/26-27/0001", "PROCESSED", "SINGLE_INVOICE", 1000, 83.0, 500, 84.0)

	bundle, err := env.svc.PreviewPaymentVoucher("PAY-TALLY-GAIN")
	if err != nil {
		t.Fatalf("PreviewPaymentVoucher: %v", err)
	}
	if !bundle.Eligible || bundle.Preview == nil {
		t.Fatalf("expected eligible preview, got eligible=%v reason=%s", bundle.Eligible, bundle.IneligibleReason)
	}
	if bundle.Preview.TotalDrINR != bundle.Preview.TotalCrINR || bundle.Preview.TotalDrINR != 84500 {
		t.Fatalf("expected balanced Dr/Cr = 84500, got Dr=%d Cr=%d", bundle.Preview.TotalDrINR, bundle.Preview.TotalCrINR)
	}

	xmlRes, err := env.svc.ExportPaymentVoucherXML(models.TallyPaymentPushRequest{
		PaymentID:          "PAY-TALLY-GAIN",
		ExpectedSourceHash: bundle.Preview.SourceHash,
	})
	if err != nil {
		t.Fatalf("ExportPaymentVoucherXML: %v", err)
	}
	if !strings.Contains(xmlRes.XMLContent, "Shinhan Bank - Current A/c") || !strings.Contains(xmlRes.XMLContent, "Foreign Exchange Gain") {
		t.Fatalf("expected AD Bank and Forex Gain ledgers in XML:\n%s", xmlRes.XMLContent)
	}

	logs, err := env.svc.ListPaymentPushLogs("PAY-TALLY-GAIN")
	if err != nil || len(logs) != 1 || logs[0].Status != "XML_EXPORTED" {
		t.Fatalf("expected 1 XML_EXPORTED log, got %+v (err=%v)", logs, err)
	}
}

func TestPreviewPaymentVoucher_ForexLossAndIneligibleCases(t *testing.T) {
	env := setupTestEnv(t, "comp_tally_pay_2")
	// BOE rate 84.0 -> Booked 84,000 INR; Bank rate 85.5 -> Paid 85,500 INR => Forex Loss 1,500 INR
	seedPaymentForTallyTest(t, env, "PAY-TALLY-LOSS", "PAY/26-27/0002", "PROCESSED", "SINGLE_INVOICE", 1000, 85.5, 0, 84.0)

	bundle, err := env.svc.PreviewPaymentVoucher("PAY-TALLY-LOSS")
	if err != nil {
		t.Fatalf("PreviewPaymentVoucher(loss): %v", err)
	}
	if !bundle.Eligible || bundle.Preview == nil {
		t.Fatalf("expected eligible loss preview, got %+v", bundle)
	}
	if bundle.Preview.TotalDrINR != bundle.Preview.TotalCrINR || bundle.Preview.TotalDrINR != 85500 {
		t.Fatalf("expected balanced Dr/Cr = 85500, got Dr=%d Cr=%d", bundle.Preview.TotalDrINR, bundle.Preview.TotalCrINR)
	}

	// DRAFT, CANCELLED, ADVANCE_ADJUSTMENT should be ineligible
	seedPaymentForTallyTest(t, env, "PAY-TALLY-DRAFT", "PAY/26-27/0003", "DRAFT", "SINGLE_INVOICE", 500, 85.0, 0, 84.0)
	seedPaymentForTallyTest(t, env, "PAY-TALLY-CANC", "PAY/26-27/0004", "CANCELLED", "SINGLE_INVOICE", 500, 85.0, 0, 84.0)
	seedPaymentForTallyTest(t, env, "PAY-TALLY-ADJ", "PAY/26-27/0005", "PROCESSED", "ADVANCE_ADJUSTMENT", 0, 85.0, 0, 84.0)

	for _, id := range []string{"PAY-TALLY-DRAFT", "PAY-TALLY-CANC", "PAY-TALLY-ADJ"} {
		b, err := env.svc.PreviewPaymentVoucher(id)
		if err != nil {
			t.Fatalf("PreviewPaymentVoucher(%s): %v", id, err)
		}
		if b.Eligible {
			t.Fatalf("expected %s to be ineligible", id)
		}
	}
}

func TestPushPaymentVoucher_LivePushAndIdempotency(t *testing.T) {
	env := setupTestEnv(t, "comp_tally_pay_3")
	seedPaymentForTallyTest(t, env, "PAY-TALLY-PUSH", "PAY/26-27/0006", "PROCESSED", "SINGLE_INVOICE", 1000, 84.0, 0, 84.0)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<RESPONSE><CREATED>1</CREATED><ALTERED>0</ALTERED><DELETED>0</DELETED><ERRORS>0</ERRORS><EXCEPTIONS>0</EXCEPTIONS><LASTVCHID>991</LASTVCHID><LASTMID>991</LASTMID></RESPONSE>`))
	}))
	defer srv.Close()

	settings, err := env.svc.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if _, err := env.svc.SaveSettings(models.TallySettingsInput{
		ServerURL:                 srv.URL,
		TallyCompanyName:          "Test Company",
		InvoiceVoucherType:        settings.InvoiceVoucherType,
		BOEVoucherType:            settings.BOEVoucherType,
		DefaultPurchaseLedger:     settings.DefaultPurchaseLedger,
		IGSTLedger:                settings.IGSTLedger,
		CustomsDutyLedger:         settings.CustomsDutyLedger,
		CustomsAdvanceLedger:      settings.CustomsAdvanceLedger,
		InvoiceSupplierRefType:    settings.InvoiceSupplierRefType,
		BOEAdvanceRefType:         settings.BOEAdvanceRefType,
		LivePushEnabled:           true,
		RequireDeliveryForPush:    settings.RequireDeliveryForPush,
		LiveDuplicateCheckEnabled: settings.LiveDuplicateCheckEnabled,
		AIFirewallEnabled:         settings.AIFirewallEnabled,
		ExpenseVoucherType:        settings.ExpenseVoucherType,
		ExpenseCGSTLedger:         settings.ExpenseCGSTLedger,
		ExpenseSGSTLedger:         settings.ExpenseSGSTLedger,
		ExpenseIGSTLedger:         settings.ExpenseIGSTLedger,
		ExpenseTDSLedger:          settings.ExpenseTDSLedger,
		ExpenseRoundOffLedger:     settings.ExpenseRoundOffLedger,
		ExpenseDefaultVoucherDate: settings.ExpenseDefaultVoucherDate,
		ExpenseLineRefSource:      settings.ExpenseLineRefSource,
		ExpenseNarrationTemplate:  settings.ExpenseNarrationTemplate,
	}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	res, err := env.svc.PushPaymentVoucher(models.TallyPaymentPushRequest{
		PaymentID: "PAY-TALLY-PUSH",
	})
	if err != nil {
		t.Fatalf("PushPaymentVoucher: %v", err)
	}
	if res.Status != "PUSHED" || res.TallyMasterID != "991" {
		t.Fatalf("expected PUSHED with MasterID 991, got %+v", res)
	}

	// Second push must be blocked by active idempotency lock
	if _, err := env.svc.PushPaymentVoucher(models.TallyPaymentPushRequest{
		PaymentID: "PAY-TALLY-PUSH",
	}); err == nil || !strings.Contains(err.Error(), "active Tally lock") {
		t.Fatalf("expected active Tally lock error on second push, got: %v", err)
	}
}
