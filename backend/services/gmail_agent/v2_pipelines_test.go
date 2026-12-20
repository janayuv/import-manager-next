package gmail_agent

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janayuv/import-manager-next/backend/crypto"
	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/ai"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/boe"
	"github.com/janayuv/import-manager-next/backend/services/expenses"
	"github.com/janayuv/import-manager-next/backend/services/payment_po"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

type stubLogisticsExtractor struct {
	res models.AIExtractedLogisticsResult
}

func (s *stubLogisticsExtractor) ExtractLogisticsEmail(ctx context.Context, in models.AIExtractedLogisticsInput) (models.AIExtractedLogisticsResult, error) {
	return s.res, nil
}

func setupGmailV2Env(t *testing.T) (*Service, *ai.Service, *boe.Service, *expenses.Service, *payment_po.Service, *connection.Manager) {
	t.Helper()
	dbKey := "gmail-v2-test-key-0123456789abcdef"
	tmpDir := t.TempDir()
	mgr, err := connection.OpenEncrypted(filepath.Join(tmpDir, "gv2.db"), dbKey)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	db := mgr.DB()
	if _, err := migrations.Run(context.Background(), db, "2.22.0", nil); err != nil {
		t.Fatalf("migrate db: %v", err)
	}
	aud := audit.NewService(db)
	sec := security.NewService(db, false, aud)
	if _, err := sec.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("admin setup: %v", err)
	}
	rc := connection.NewRestoreControl()
	aiSvc := ai.NewService(db, sec, aud, nil)
	aiSvc.SetRestoreControl(rc)
	attDir := filepath.Join(tmpDir, "attachments")
	boeSvc := boe.NewService(db, sec, aud, attDir)
	expSvc := expenses.NewService(db, sec, aud, attDir)
	paySvc := payment_po.NewService(db, sec, aud)

	svc := NewService(db, sec, aud, nil, "comp_default", dbKey)
	svc.SetRestoreControl(rc)
	svc.SetVendorMemory(aiSvc)
	svc.SetBOEService(boeSvc)
	svc.SetExpensesService(expSvc)
	svc.SetPaymentPOService(paySvc)
	return svc, aiSvc, boeSvc, expSvc, paySvc, mgr
}

func encryptTestPDF(t *testing.T, dbKey string, raw []byte) []byte {
	t.Helper()
	enc, err := crypto.EncryptBytesAESGCM(raw, []byte(dbKey))
	if err != nil {
		t.Fatalf("encrypt pdf: %v", err)
	}
	return enc
}

func TestClassifyAttachmentHeuristic_NoSubstringFalsePositives(t *testing.T) {
	cases := []struct {
		name string
		fn   string
		text string
		cat  string
		act  string
	}{
		{"purchase_invoice must NOT match cha+inv", "purchase_invoice.pdf", "Commercial Invoice #1234", "", ""},
		{"cooling_fan_invoice must NOT match coo", "cooling_fan_invoice.pdf", "Commercial Invoice for cooling fans", "", ""},
		{"pre-alert with COO mention in text", "INV-9988.pdf", "Commercial Invoice INV-9988\nCertificate of Origin enclosed", "", ""},
		{"standalone CHA bill", "CHA_Bill_991.pdf", "Customs House Agent Bill\nAgency Charges INR 12000", "CHA_BILL", proposalActionStageExpenseBill},
		{"standalone Freight bill", "Freight_INV_44.pdf", "Ocean freight charges THC charges", "FREIGHT_BILL", proposalActionStageExpenseBill},
		{"standalone BOE PDF", "BOE_778899.pdf", "BILL OF ENTRY FOR HOME CONSUMPTION\nBE No: 778899\nAssessable Value: 400000", "BOE_COPY", proposalActionStageBOE},
		{"standalone COO cert", "COO_JP_2026.pdf", "Certificate of Origin India-Japan CEPA", "COMPLIANCE_CERT", proposalActionAttachCompliance},
		{"standalone SWIFT payment advice", "SWIFT_TT_01.pdf", "SWIFT copy remittance advice USD 5000", "PAYMENT_ADVICE", proposalActionStagePayment},
	}
	for _, tc := range cases {
		cat, act := ClassifyAttachmentHeuristic(tc.fn, tc.text)
		if cat != tc.cat || act != tc.act {
			t.Errorf("%s: got (%q, %q), want (%q, %q)", tc.name, cat, act, tc.cat, tc.act)
		}
	}
}

func TestGmailV2_MixedBundleCoexistence_ExpenseTaxAndAttachments_DoubleApprove_BOEOverwrite_Compliance_Payment(t *testing.T) {
	svc, _, boeSvc, expSvc, paySvc, mgr := setupGmailV2Env(t)
	db := mgr.DB()
	dbKey := "gmail-v2-test-key-0123456789abcdef"
	ctx := context.Background()

	// Seed company profile + masters.
	if _, err := db.Exec(`INSERT OR REPLACE INTO company_profile (id, name, short_code, gstin, state) VALUES ('comp_default', 'Demo Imports', 'DEMO', '33AAACD1111A1Z5', 'Tamil Nadu')`); err != nil {
		t.Fatalf("seed company_profile: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO suppliers (id, supplier_name, country, email, is_active) VALUES ('sup1', 'Apex Global', 'Japan', 'sales@apex.jp', 1)`); err != nil {
		t.Fatalf("seed supplier: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, status)
		VALUES ('ship1', 'sup1', 'INV-V2-100', '2026-12-01', 'General', 5000, 'USD', 'CIF', 'in-transit')`); err != nil {
		t.Fatalf("seed shipment: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO service_providers (id, name, contact_email, gstin, state) VALUES ('sp1', 'FastTrack CHA', 'billing@fasttrack.in', '33AAACA1234A1Z5', 'Tamil Nadu')`); err != nil {
		t.Fatalf("seed service_provider: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO expense_types (id, name, default_cgst_rate, default_sgst_rate, default_igst_rate, default_cgst_rate_bp, default_sgst_rate_bp, default_igst_rate_bp, is_active) VALUES ('et1', 'Agency Charges', 9, 9, 18, 900, 900, 1800, 1)`); err != nil {
		t.Fatalf("seed et1: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO expense_types (id, name, default_cgst_rate, default_sgst_rate, default_igst_rate, default_cgst_rate_bp, default_sgst_rate_bp, default_igst_rate_bp, is_active) VALUES ('et2', 'CHA Clearing', 9, 9, 18, 900, 900, 1800, 1)`); err != nil {
		t.Fatalf("seed et2: %v", err)
	}
	po, err := paySvc.CreatePurchaseOrder(models.PurchaseOrderInput{
		PONumber:   "PO-V2-001",
		PODate:     "2026-11-15",
		SupplierID: "sup1",
		Currency:   "USD",
		Incoterm:   "FOB",
		LineItems: []models.POLineItemInput{
			{PartNumber: "P-1", ItemDescription: "Bearing", Quantity: 10, Unit: "NOS", UnitPrice: 500},
		},
	})
	if err != nil {
		t.Fatalf("seed PO: %v", err)
	}

	// 1. Mixed bundle coexistence: Commercial Invoice + CHA Bill + COO mentioning "certificate of origin" in subject
	//    MUST produce BOTH EMAIL_SHIPMENT proposal AND CHA sibling — never hijacking the commercial invoice!
	if _, err := db.Exec(`
		INSERT INTO gmail_agent_emails (id, gmail_message_id, from_header, subject, body_text, processing_status)
		VALUES ('EML-MIX', 'msg-mix-1', 'billing@fasttrack.in', 'Pre-alert INV-V2-100 with Certificate of Origin', 'Attached invoice & CHA bill', 'PENDING_AI')
	`); err != nil {
		t.Fatalf("seed EML-MIX: %v", err)
	}
	boePDF := encryptTestPDF(t, dbKey, []byte("%PDF-1.4 BOE"))
	chaPDF := encryptTestPDF(t, dbKey, []byte("%PDF-1.4 CHA"))
	invPDF := encryptTestPDF(t, dbKey, []byte("%PDF-1.4 INV"))
	if _, err := db.Exec(`
		INSERT INTO gmail_agent_attachments (id, email_id, filename, mime_type, size_bytes, encrypted_payload, extracted_text, prep_status) VALUES
		('ATT-INV', 'EML-MIX', 'purchase_invoice.pdf', 'application/pdf', 12, ?, 'Commercial Invoice INV-V2-100', 'READY'),
		('ATT-CHA', 'EML-MIX', 'CHA_Bill_991.pdf', 'application/pdf', 12, ?, 'Customs House Agent Bill\nInvoice: CHA-991\nDate: 2026-12-11\nShipment INV-V2-100\nAgency Charges INR 10000', 'READY')`,
		invPDF, chaPDF,
	); err != nil {
		t.Fatalf("seed mixed attachments: %v", err)
	}

	ext := &stubLogisticsExtractor{res: models.AIExtractedLogisticsResult{
		DocCategory:   "COMMERCIAL_INVOICE",
		SupplierName:  "Apex Global",
		InvoiceNumber: "INV-V2-100",
		Currency:      "USD",
		TotalValue:    5000,
	}}
	if _, err := svc.extractAndStageProposal(ctx, db, "comp_default", "EML-MIX", "admin", nil, ext); err != nil {
		t.Fatalf("extractAndStageProposal mixed failed: %v", err)
	}
	props, err := svc.ListProposals("NEEDS_ACTION")
	if err != nil || len(props) != 2 {
		t.Fatalf("expected 2 coexisting proposals (shipment + CHA bill), got %d err=%v", len(props), err)
	}
	var chaPropID, shipPropID string
	for _, p := range props {
		if p.ProposalAction == proposalActionStageExpenseBill {
			chaPropID = p.ID
		} else {
			shipPropID = p.ID
		}
	}
	if chaPropID == "" || shipPropID == "" {
		t.Fatalf("expected both shipment & CHA siblings, got ship=%q cha=%q", shipPropID, chaPropID)
	}

	// 2. Approve STAGE_EXPENSE_BILL through real expenses.Service:
	//    - Bogus frontend GST rates (0%) MUST be overridden by server-side Go ResolveLineTaxRates (9%+9%=18%)!
	//    - Expense PDF MUST be durably stored in expense_attachments BEFORE encrypted blob wipe!
	//    - Double-approve MUST fail cleanly and create strictly 1 expense invoice!
	chaDetail, _ := svc.GetProposalDetail(chaPropID)
	var chaP models.GmailExpenseStagePayload
	_ = json.Unmarshal([]byte(chaDetail.SubPayloadJSON), &chaP)
	chaP.ProviderID = "sp1"
	chaP.MatchedShipmentID = "ship1"
	chaP.VendorInvoiceDate = "2026-12-11"
	chaP.Lines[0].ExpenseTypeID = "et2"
	chaP.Lines[0].ExpenseTypeName = "CHA Clearing"
	chaP.Lines[0].CGSTRate = 0 // bogus client rate
	chaP.Lines[0].SGSTRate = 0
	chaP.Lines[0].IGSTRate = 0
	// First verify GSTR-2B mismatch guard blocks when billed total differs > ₹1 from server-computed ₹11,800.
	chaP.TotalGrossINR = 10000
	chaP.ConfirmTotalMismatch = false
	chaMismatch, _ := json.Marshal(chaP)
	if _, err := svc.ApproveSubProposal(models.ApproveGmailSubProposalInput{
		ProposalID:     chaPropID,
		SubPayloadJSON: string(chaMismatch),
	}); err == nil || !strings.Contains(err.Error(), "GSTR-2B total mismatch") {
		t.Fatalf("expected GSTR-2B total mismatch block, got %v", err)
	}
	// Matching total (₹11,800) succeeds and still overrides bogus client GST rates with server rates.
	chaP.TotalGrossINR = 11800
	chaEdited, _ := json.Marshal(chaP)

	resCHA, err := svc.ApproveSubProposal(models.ApproveGmailSubProposalInput{
		ProposalID:     chaPropID,
		SubPayloadJSON: string(chaEdited),
	})
	if err != nil {
		t.Fatalf("ApproveSubProposal CHA failed: %v", err)
	}
	savedInv, err := expSvc.GetExpenseInvoice(resCHA.ApprovedEntityID)
	if err != nil {
		t.Fatalf("GetExpenseInvoice failed: %v", err)
	}
	// Base 10000 INR -> server-side Tamil Nadu intra-state 9% CGST + 9% SGST = 11800 INR (1180000 paise)!
	if savedInv.TotalAmountPaise != 1180000 {
		t.Fatalf("expected server-side Go GST math total=1180000 paise, got %d", savedInv.TotalAmountPaise)
	}
	expAtts, err := expSvc.ListAttachments(savedInv.Lines[0].ID)
	if err != nil || len(expAtts) != 1 || expAtts[0].FileName != "CHA_Bill_991.pdf" {
		t.Fatalf("expected CHA PDF persisted in expense_attachments, got %+v err=%v", expAtts, err)
	}
	// Invoice attachment payload MUST still survive because shipment sibling is pending!
	var invLen int
	_ = db.QueryRow(`SELECT COALESCE(LENGTH(encrypted_payload), 0) FROM gmail_agent_attachments WHERE id = 'ATT-INV'`).Scan(&invLen)
	if invLen == 0 {
		t.Fatalf("shipment invoice attachment prematurely wiped!")
	}
	// Double-approve MUST fail!
	if _, err := svc.ApproveSubProposal(models.ApproveGmailSubProposalInput{
		ProposalID:     chaPropID,
		SubPayloadJSON: string(chaEdited),
	}); err == nil {
		t.Fatalf("expected double-approve to fail cleanly")
	}

	// 3. STAGE_BOE via real boe.Service:
	//    - Missing beDate / portCode MUST be rejected (never fabricated!).
	//    - Existing BOE MUST NOT be silently overwritten!
	//    - New BOE links shipments.boe_id AND saves PDF into boe_attachments!
	_, _ = db.Exec(`INSERT INTO gmail_agent_emails (id, gmail_message_id, subject, body_text, processing_status) VALUES ('EML-BOE', 'msg-boe', 'BOE Copy', '', 'PENDING_AI')`)
	_, _ = db.Exec(`INSERT INTO gmail_agent_attachments (id, email_id, filename, mime_type, size_bytes, encrypted_payload, extracted_text, prep_status)
		VALUES ('ATT-BOE', 'EML-BOE', 'BOE_778899.pdf', 'application/pdf', 12, ?, 'BILL OF ENTRY FOR HOME CONSUMPTION\nBE No: 778899\nBE Date: 2026-12-10\nLocation: INMAA1\nInvoice No: INV-V2-100\nAssessable Value: 400000\nTotal Duty: 95000', 'READY')`, boePDF)
	v2BOE, _, _, _ := partitionEmailAttachments(ctx, db, "EML-BOE", "BOE Copy", "")
	boePropID, _, err := svc.stageV2AttachmentProposals(ctx, db, "EML-BOE", "BOE Copy", "cha@fasttrack.in", "", v2BOE, 1, false)
	if err != nil {
		t.Fatalf("stage BOE failed: %v", err)
	}
	// Reject missing date/port.
	if _, err := svc.ApproveSubProposal(models.ApproveGmailSubProposalInput{
		ProposalID:     boePropID,
		SubPayloadJSON: `{"beNumber":"778899","beDate":"","portCode":""}`,
	}); err == nil {
		t.Fatalf("expected missing BE date/port to be rejected")
	}
	// Seed conflicting existing BOE -> must reject silent overwrite!
	if _, err := boeSvc.Create(models.BOEDetailInput{
		BENumber: "778899", BEDate: "2026-12-10", Location: "INMAA1", TotalAssessmentValue: 500000, DutyAmount: 120000,
	}); err != nil {
		t.Fatalf("seed existing BOE: %v", err)
	}
	if _, err := svc.ApproveSubProposal(models.ApproveGmailSubProposalInput{
		ProposalID:     boePropID,
		SubPayloadJSON: `{"beNumber":"778899","beDate":"2026-12-10","portCode":"INMAA1","assessableValue":400000,"totalDuty":95000}`,
	}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected overwrite protection error, got %v", err)
	}
	// Approve with a fresh BE number -> links shipments.boe_id + persists PDF into boe_attachments!
	resBOE, err := svc.ApproveSubProposal(models.ApproveGmailSubProposalInput{
		ProposalID:     boePropID,
		SubPayloadJSON: `{"beNumber":"889900","beDate":"2026-12-12","portCode":"INMAA4","assessableValue":400000,"totalDuty":95000,"matchedShipmentId":"ship1"}`,
	})
	if err != nil {
		t.Fatalf("ApproveSubProposal new BOE failed: %v", err)
	}
	var linkedBOEID string
	_ = db.QueryRow(`SELECT COALESCE(boe_id,'') FROM shipments WHERE id = 'ship1'`).Scan(&linkedBOEID)
	if linkedBOEID != resBOE.ApprovedEntityID {
		t.Fatalf("expected shipments.boe_id=%s, got %q", resBOE.ApprovedEntityID, linkedBOEID)
	}
	boeAtts, err := boeSvc.ListAttachmentsByBOE(resBOE.ApprovedEntityID)
	if err != nil || len(boeAtts) != 1 || boeAtts[0].FileName != "BOE_778899.pdf" {
		t.Fatalf("expected BOE PDF persisted in boe_attachments, got %+v err=%v", boeAtts, err)
	}

	// 4. ATTACH_COMPLIANCE_DOC persists COO PDF into boe_attachments!
	cooPDF := encryptTestPDF(t, dbKey, []byte("%PDF-1.4 COO"))
	_, _ = db.Exec(`INSERT INTO gmail_agent_emails (id, gmail_message_id, subject, body_text, processing_status) VALUES ('EML-COO', 'msg-coo', 'COO', '', 'PENDING_AI')`)
	_, _ = db.Exec(`INSERT INTO gmail_agent_attachments (id, email_id, filename, mime_type, size_bytes, encrypted_payload, extracted_text, prep_status)
		VALUES ('ATT-COO', 'EML-COO', 'COO_JP.pdf', 'application/pdf', 12, ?, 'Certificate of Origin India-Japan CEPA', 'READY')`, cooPDF)
	v2COO, _, _, _ := partitionEmailAttachments(ctx, db, "EML-COO", "COO", "")
	cooPropID, _, err := svc.stageV2AttachmentProposals(ctx, db, "EML-COO", "COO", "sales@apex.jp", "", v2COO, 1, false)
	if err != nil {
		t.Fatalf("stage COO failed: %v", err)
	}
	resCOO, err := svc.ApproveSubProposal(models.ApproveGmailSubProposalInput{
		ProposalID:     cooPropID,
		SubPayloadJSON: `{"documentKind":"COO","matchedShipmentId":"ship1"}`,
	})
	if err != nil {
		t.Fatalf("ApproveSubProposal COO failed: %v", err)
	}
	if resCOO.ApprovedEntityType != "BOE_ATTACHMENT" {
		t.Fatalf("expected BOE_ATTACHMENT, got %q", resCOO.ApprovedEntityType)
	}
	boeAttsAfter, _ := boeSvc.ListAttachmentsByBOE(resBOE.ApprovedEntityID)
	if len(boeAttsAfter) != 2 {
		t.Fatalf("expected 2 attachments (BOE + COO) in boe_attachments, got %d", len(boeAttsAfter))
	}

	// 5. STAGE_PAYMENT via real payment_po.Service:
	//    - Rejects exchangeRate=1.0 for USD!
	//    - Creates canonical PAY-YYYY-NNNN voucher + allocation!
	_, _ = db.Exec(`INSERT INTO gmail_agent_emails (id, gmail_message_id, subject, body_text, processing_status) VALUES ('EML-PAY', 'msg-pay', 'SWIFT', '', 'PENDING_AI')`)
	_, _ = db.Exec(`INSERT INTO gmail_agent_attachments (id, email_id, filename, mime_type, size_bytes, extracted_text, prep_status)
		VALUES ('ATT-PAY', 'EML-PAY', 'SWIFT_01.pdf', 'application/pdf', 10, 'SWIFT copy remittance advice USD 1000', 'READY')`)
	v2Pay, _, _, _ := partitionEmailAttachments(ctx, db, "EML-PAY", "SWIFT", "")
	payPropID, _, err := svc.stageV2AttachmentProposals(ctx, db, "EML-PAY", "SWIFT", "sales@apex.jp", "", v2Pay, 1, false)
	if err != nil {
		t.Fatalf("stage payment failed: %v", err)
	}
	if _, err := svc.ApproveSubProposal(models.ApproveGmailSubProposalInput{
		ProposalID:     payPropID,
		SubPayloadJSON: `{"supplierId":"sup1","currency":"USD","exchangeRate":1.0,"amount":1000,"paymentDate":"2026-12-12","matchedPoId":"` + po.ID + `"}`,
	}); err == nil {
		t.Fatalf("expected USD payment with exchangeRate=1.0 to be rejected")
	}
	resPay, err := svc.ApproveSubProposal(models.ApproveGmailSubProposalInput{
		ProposalID:     payPropID,
		SubPayloadJSON: `{"supplierId":"sup1","currency":"USD","exchangeRate":85.5,"amount":1000,"paymentDate":"2026-12-12","referenceNumber":"UTR-9988","matchedPoId":"` + po.ID + `"}`,
	})
	if err != nil {
		t.Fatalf("ApproveSubProposal payment failed: %v", err)
	}
	savedPay, err := paySvc.GetPayment(resPay.ApprovedEntityID)
	if err != nil {
		t.Fatalf("GetPayment failed: %v", err)
	}
	if !strings.HasPrefix(savedPay.VoucherNumber, "PAY-") || savedPay.ExchangeRate != 85.5 || len(savedPay.Allocations) != 1 {
		t.Fatalf("unexpected created payment: %+v", savedPay)
	}
}

func TestGmailV2_AttachmentAnchoredIdentity_AndIgnoreSiblingSafety(t *testing.T) {
	svc, _, _, _, _, mgr := setupGmailV2Env(t)
	db := mgr.DB()
	ctx := context.Background()

	_, _ = db.Exec(`INSERT INTO gmail_agent_emails (id, gmail_message_id, subject, body_text, processing_status)
		VALUES ('EML-OBS', 'msg-obs', 'Mixed', '', 'PENDING_AI')`)
	_, _ = db.Exec(`INSERT INTO gmail_agent_attachments (id, email_id, filename, mime_type, size_bytes, encrypted_payload, extracted_text, prep_status) VALUES
		('ATT-1', 'EML-OBS', 'SWIFT_1.pdf', 'application/pdf', 50, X'0102', 'Remittance advice USD 1000', 'READY'),
		('ATT-2', 'EML-OBS', 'COO_2.pdf', 'application/pdf', 50, X'0304', 'Certificate of Origin India-Japan CEPA', 'READY')`)

	v2, _, _, _ := partitionEmailAttachments(ctx, db, "EML-OBS", "Mixed", "")
	_, _, err := svc.stageV2AttachmentProposals(ctx, db, "EML-OBS", "Mixed", "ops@sup.jp", "", v2, 1, false)
	if err != nil {
		t.Fatalf("stage 2 siblings: %v", err)
	}
	props, _ := svc.ListProposals("NEEDS_ACTION")
	if len(props) != 2 {
		t.Fatalf("expected 2 siblings, got %d", len(props))
	}

	// Ignoring ONE sibling keeps parent email PROCESSED.
	if _, err := svc.IgnoreProposal(props[0].ID); err != nil {
		t.Fatalf("IgnoreProposal failed: %v", err)
	}
	var emailStatus string
	_ = db.QueryRow(`SELECT processing_status FROM gmail_agent_emails WHERE id = 'EML-OBS'`).Scan(&emailStatus)
	if emailStatus != "PROCESSED" {
		t.Fatalf("expected parent email PROCESSED when 1 of 2 ignored, got %q", emailStatus)
	}

	// Remove ATT-2 and add ATT-0 (shifts positional order!) -> ATT-1 keeps its identity and ATT-2 becomes OBSOLETE.
	_, _ = db.Exec(`DELETE FROM gmail_agent_attachments WHERE id = 'ATT-2'`)
	_, _ = db.Exec(`INSERT INTO gmail_agent_attachments (id, email_id, filename, mime_type, size_bytes, encrypted_payload, extracted_text, prep_status)
		VALUES ('ATT-0', 'EML-OBS', 'BOE_0.pdf', 'application/pdf', 50, X'0506', 'BILL OF ENTRY FOR HOME CONSUMPTION\nBE No: 112233\nAssessable Value: 100000', 'READY')`)

	v2Next, _, _, _ := partitionEmailAttachments(ctx, db, "EML-OBS", "Mixed", "")
	if _, _, err := svc.stageV2AttachmentProposals(ctx, db, "EML-OBS", "Mixed", "ops@sup.jp", "", v2Next, 1, false); err != nil {
		t.Fatalf("re-stage shifted attachments: %v", err)
	}
	var att2Status string
	_ = db.QueryRow(`SELECT approval_status FROM gmail_agent_proposals WHERE email_id = 'EML-OBS' AND source_attachment_key = 'ATT-2'`).Scan(&att2Status)
	if att2Status != "OBSOLETE" {
		t.Fatalf("expected removed ATT-2 marked OBSOLETE, got %q", att2Status)
	}
	var att0Count int
	_ = db.QueryRow(`SELECT COUNT(*) FROM gmail_agent_proposals WHERE email_id = 'EML-OBS' AND source_attachment_key = 'ATT-0'`).Scan(&att0Count)
	if att0Count != 1 {
		t.Fatalf("expected new ATT-0 staged independently without positional collision, got %d", att0Count)
	}
}

func TestGmailV2_SignatureImagesIgnored_AndExpenseMismatchConfirm(t *testing.T) {
	svc, _, _, expSvc, _, mgr := setupGmailV2Env(t)
	db := mgr.DB()
	ctx := context.Background()

	if _, err := db.Exec(`INSERT OR REPLACE INTO company_profile (id, name, short_code, gstin, state) VALUES ('comp_default', 'Demo Imports', 'DEMO', '33AAACD1111A1Z5', 'Tamil Nadu')`); err != nil {
		t.Fatalf("seed company_profile: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO suppliers (id, supplier_name, country, email, is_active) VALUES ('sup1', 'Apex Global', 'Japan', 'sales@apex.jp', 1)`); err != nil {
		t.Fatalf("seed supplier: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, status)
		VALUES ('ship1', 'sup1', 'INV-SIG-1', '2026-12-01', 'General', 1000, 'USD', 'CIF', 'in-transit')`); err != nil {
		t.Fatalf("seed shipment: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO service_providers (id, name, contact_email, gstin, state) VALUES ('sp1', 'FastTrack CHA', 'billing@fasttrack.in', '33AAACA1234A1Z5', 'Tamil Nadu')`); err != nil {
		t.Fatalf("seed service_provider: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO expense_types (id, name, default_cgst_rate, default_sgst_rate, default_igst_rate, default_cgst_rate_bp, default_sgst_rate_bp, default_igst_rate_bp, is_active) VALUES ('et1', 'Agency Charges', 9, 9, 18, 900, 900, 1800, 1)`); err != nil {
		t.Fatalf("seed et1: %v", err)
	}

	// CHA bill + inline signature logo (image001.png, 4 KB, empty extracted_text) -> MUST NOT trigger shipment path!
	_, _ = db.Exec(`INSERT INTO gmail_agent_emails (id, gmail_message_id, subject, body_text, processing_status)
		VALUES ('EML-SIG', 'msg-sig-1', 'CHA Bill INV-SIG-1', 'Please find CHA bill', 'PENDING_AI')`)
	_, _ = db.Exec(`INSERT INTO gmail_agent_attachments (id, email_id, filename, mime_type, size_bytes, extracted_text, prep_status) VALUES
		('ATT-SIG-CHA', 'EML-SIG', 'CHA_Bill_55.pdf', 'application/pdf', 20480, 'Customs House Agent Bill\nInvoice: CHA-55\nDate: 2026-12-11\nAgency Charges INR 10000', 'READY'),
		('ATT-SIG-IMG', 'EML-SIG', 'image001.png', 'image/png', 4096, '', 'READY')`)

	v2Targets, shipmentAttIDs, hasAny, err := partitionEmailAttachments(ctx, db, "EML-SIG", "CHA Bill INV-SIG-1", "Please find CHA bill")
	if err != nil {
		t.Fatalf("partitionEmailAttachments failed: %v", err)
	}
	if !hasAny || len(v2Targets) != 1 || len(shipmentAttIDs) != 0 {
		t.Fatalf("expected only CHA v2 target and 0 shipment attachments (logo ignored), got hasAny=%v v2=%d ship=%d", hasAny, len(v2Targets), len(shipmentAttIDs))
	}

	// Stage CHA bill and verify ConfirmTotalMismatch allows explicit override when billed total differs > ₹1.
	chaPropID, _, err := svc.stageV2AttachmentProposals(ctx, db, "EML-SIG", "CHA Bill INV-SIG-1", "billing@fasttrack.in", "", v2Targets, 1, false)
	if err != nil {
		t.Fatalf("stage CHA bill failed: %v", err)
	}
	payloadBlocked := `{"providerId":"sp1","matchedShipmentId":"ship1","vendorInvoiceNo":"CHA-55","vendorInvoiceDate":"2026-12-11","totalGrossInr":10500,"lines":[{"rawLabel":"Agency Charges","expenseTypeId":"et1","expenseTypeName":"Agency Charges","amountInr":10000}]}`
	if _, err := svc.ApproveSubProposal(models.ApproveGmailSubProposalInput{
		ProposalID:     chaPropID,
		SubPayloadJSON: payloadBlocked,
	}); err == nil || !strings.Contains(err.Error(), "GSTR-2B total mismatch") {
		t.Fatalf("expected GSTR-2B mismatch error without confirmTotalMismatch, got %v", err)
	}
	payloadConfirmed := `{"providerId":"sp1","matchedShipmentId":"ship1","vendorInvoiceNo":"CHA-55","vendorInvoiceDate":"2026-12-11","totalGrossInr":10500,"confirmTotalMismatch":true,"lines":[{"rawLabel":"Agency Charges","expenseTypeId":"et1","expenseTypeName":"Agency Charges","amountInr":10000}]}`
	res, err := svc.ApproveSubProposal(models.ApproveGmailSubProposalInput{
		ProposalID:     chaPropID,
		SubPayloadJSON: payloadConfirmed,
	})
	if err != nil {
		t.Fatalf("expected confirmTotalMismatch=true to succeed, got %v", err)
	}
	savedInv, err := expSvc.GetExpenseInvoice(res.ApprovedEntityID)
	if err != nil || savedInv.TotalAmountPaise != 1180000 {
		t.Fatalf("expected server-computed 1180000 paise, got %+v err=%v", savedInv, err)
	}
}

func TestGmailV2_BOEPreflightAndPartialRetry_AndPaymentRetryIdempotency(t *testing.T) {
	svc, _, boeSvc, _, paySvc, mgr := setupGmailV2Env(t)
	db := mgr.DB()
	dbKey := "gmail-v2-test-key-0123456789abcdef"
	ctx := context.Background()

	_, _ = db.Exec(`INSERT OR REPLACE INTO company_profile (id, name, short_code, gstin, state) VALUES ('comp_default', 'Demo Imports', 'DEMO', '33AAACD1111A1Z5', 'Tamil Nadu')`)
	_, _ = db.Exec(`INSERT INTO suppliers (id, supplier_name, country, email, is_active) VALUES ('sup1', 'Apex Global', 'Japan', 'sales@apex.jp', 1)`)
	_, _ = db.Exec(`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, status, is_frozen)
		VALUES ('ship-frozen', 'sup1', 'INV-FRZ-1', '2026-12-01', 'General', 2000, 'USD', 'CIF', 'delivered', 1)`)
	_, _ = db.Exec(`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, status, is_frozen)
		VALUES ('ship-open', 'sup1', 'INV-OPN-1', '2026-12-01', 'General', 2000, 'USD', 'CIF', 'in-transit', 0)`)

	boePDF := encryptTestPDF(t, dbKey, []byte("%PDF-1.4 BOE RETRY"))
	_, _ = db.Exec(`INSERT INTO gmail_agent_emails (id, gmail_message_id, subject, body_text, processing_status) VALUES ('EML-BOE-R', 'msg-boe-r', 'BOE', '', 'PENDING_AI')`)
	_, _ = db.Exec(`INSERT INTO gmail_agent_attachments (id, email_id, filename, mime_type, size_bytes, encrypted_payload, extracted_text, prep_status)
		VALUES ('ATT-BOE-R', 'EML-BOE-R', 'BOE_334455.pdf', 'application/pdf', 18, ?, 'BILL OF ENTRY FOR HOME CONSUMPTION\nBE No: 334455\nBE Date: 2026-12-10\nLocation: INMAA1\nAssessable Value: 300000\nTotal Duty: 60000', 'READY')`, boePDF)
	v2BOE, _, _, _ := partitionEmailAttachments(ctx, db, "EML-BOE-R", "BOE", "")
	boePropID, _, err := svc.stageV2AttachmentProposals(ctx, db, "EML-BOE-R", "BOE", "cha@fasttrack.in", "", v2BOE, 1, false)
	if err != nil {
		t.Fatalf("stage BOE retry test failed: %v", err)
	}

	// 1. Pre-flight on frozen shipment MUST fail BEFORE creating any BOE row (0 orphan BOEs!).
	if _, err := svc.ApproveSubProposal(models.ApproveGmailSubProposalInput{
		ProposalID:     boePropID,
		SubPayloadJSON: `{"beNumber":"334455","beDate":"2026-12-10","portCode":"INMAA1","assessableValue":300000,"totalDuty":60000,"matchedShipmentId":"ship-frozen"}`,
	}); err == nil || !strings.Contains(err.Error(), "frozen") {
		t.Fatalf("expected frozen shipment error, got %v", err)
	}
	var orphanCount int
	_ = db.QueryRow(`SELECT COUNT(*) FROM boe_details WHERE be_number = '334455' AND deleted_at IS NULL`).Scan(&orphanCount)
	if orphanCount != 0 {
		t.Fatalf("expected 0 orphan BOE rows after frozen pre-flight rejection, got %d", orphanCount)
	}

	// 2. Simulate partial prior run: BOE + attachment created and recorded on proposal while still PENDING_REVIEW.
	preBOE, err := boeSvc.Create(models.BOEDetailInput{
		BENumber: "334455", BEDate: "2026-12-10", Location: "INMAA1", TotalAssessmentValue: 300000, DutyAmount: 60000, BOEStage: "FIRST_COPY",
	})
	if err != nil {
		t.Fatalf("seed preBOE: %v", err)
	}
	if _, err := boeSvc.SaveAttachmentWithCategory("", preBOE.ID, "FIRST_COPY", "BOE_334455.pdf", []byte("%PDF-1.4 BOE RETRY")); err != nil {
		t.Fatalf("seed preBOE attachment: %v", err)
	}
	if _, err := db.Exec(`UPDATE gmail_agent_proposals SET approved_entity_type = 'BOE', approved_entity_id = ? WHERE id = ?`, preBOE.ID, boePropID); err != nil {
		t.Fatalf("simulate partial BOE proposal state: %v", err)
	}
	// Retry MUST reuse preBOE without "already exists" error, link ship-open, and NOT duplicate boe_attachments!
	resBOE, err := svc.ApproveSubProposal(models.ApproveGmailSubProposalInput{
		ProposalID:     boePropID,
		SubPayloadJSON: `{"beNumber":"334455","beDate":"2026-12-10","portCode":"INMAA1","assessableValue":300000,"totalDuty":60000,"matchedShipmentId":"ship-open"}`,
	})
	if err != nil {
		t.Fatalf("expected BOE retry to reuse existing proposal BOE, got %v", err)
	}
	if resBOE.ApprovedEntityID != preBOE.ID {
		t.Fatalf("expected reused BOE ID %s, got %s", preBOE.ID, resBOE.ApprovedEntityID)
	}
	boeAtts, _ := boeSvc.ListAttachmentsByBOE(preBOE.ID)
	if len(boeAtts) != 1 {
		t.Fatalf("expected strictly 1 BOE attachment after retry (no duplicate), got %d", len(boeAtts))
	}
	var linkedID string
	_ = db.QueryRow(`SELECT COALESCE(boe_id,'') FROM shipments WHERE id = 'ship-open'`).Scan(&linkedID)
	if linkedID != preBOE.ID {
		t.Fatalf("expected ship-open linked to %s, got %q", preBOE.ID, linkedID)
	}

	// 3. Payment retry idempotency: simulate prior CreatePayment committed with proposal note while proposal still PENDING_REVIEW.
	po, err := paySvc.CreatePurchaseOrder(models.PurchaseOrderInput{
		PONumber: "PO-RETRY-1", PODate: "2026-11-15", SupplierID: "sup1", Currency: "USD", Incoterm: "FOB",
		LineItems: []models.POLineItemInput{{PartNumber: "P-R", ItemDescription: "Seal", Quantity: 5, Unit: "NOS", UnitPrice: 200}},
	})
	if err != nil {
		t.Fatalf("seed PO for payment retry: %v", err)
	}
	_, _ = db.Exec(`INSERT INTO gmail_agent_emails (id, gmail_message_id, subject, body_text, processing_status) VALUES ('EML-PAY-R', 'msg-pay-r', 'SWIFT', '', 'PENDING_AI')`)
	_, _ = db.Exec(`INSERT INTO gmail_agent_attachments (id, email_id, filename, mime_type, size_bytes, extracted_text, prep_status)
		VALUES ('ATT-PAY-R', 'EML-PAY-R', 'SWIFT_R.pdf', 'application/pdf', 10, 'SWIFT copy remittance advice USD 500', 'READY')`)
	v2Pay, _, _, _ := partitionEmailAttachments(ctx, db, "EML-PAY-R", "SWIFT", "")
	payPropID, _, err := svc.stageV2AttachmentProposals(ctx, db, "EML-PAY-R", "SWIFT", "sales@apex.jp", "", v2Pay, 1, false)
	if err != nil {
		t.Fatalf("stage payment retry failed: %v", err)
	}
	prePay, err := paySvc.CreatePayment(models.PaymentInput{
		PaymentDate: "2026-12-12", SupplierID: "sup1", PaymentType: "PO_ADVANCE", PaymentMode: "TT",
		Currency: "USD", ExchangeRate: 84.0, TotalAmount: 500, ReferenceNumber: "UTR-RETRY-1",
		Notes:       "Staged via Gmail AI Agent 2.0 (proposal " + payPropID + ")",
		Allocations: []models.PaymentAllocationInput{{POID: po.ID, GrossAmount: 500}},
	})
	if err != nil {
		t.Fatalf("seed prePay: %v", err)
	}
	resPay, err := svc.ApproveSubProposal(models.ApproveGmailSubProposalInput{
		ProposalID:     payPropID,
		SubPayloadJSON: `{"supplierId":"sup1","currency":"USD","exchangeRate":84.0,"amount":500,"paymentDate":"2026-12-12","referenceNumber":"UTR-RETRY-1","matchedPoId":"` + po.ID + `"}`,
	})
	if err != nil {
		t.Fatalf("expected payment retry to succeed idempotently, got %v", err)
	}
	if resPay.ApprovedEntityID != prePay.ID {
		t.Fatalf("expected reused payment ID %s, got %s", prePay.ID, resPay.ApprovedEntityID)
	}
	var payCnt int
	_ = db.QueryRow(`SELECT COUNT(*) FROM payments WHERE notes LIKE ? AND deleted_at IS NULL`, "%(proposal "+payPropID+")%").Scan(&payCnt)
	if payCnt != 1 {
		t.Fatalf("expected strictly 1 payment row for proposal retry, got %d", payCnt)
	}
}
