package payment_po

import (
	"database/sql"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/repositories"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

// Service provides Wails-bound APIs for Purchase Orders, staged milestones, payment vouchers,
// multi-invoice batch allocation, advance reconciliation, material tracking, and payment annexures.
type Service struct {
	db             *sql.DB
	repo           *repositories.PaymentPORepository
	sec            *security.Service
	audit          *audit.Service
	attachmentsDir string
}

// NewService constructs a payment and PO Service.
func NewService(db *sql.DB, sec *security.Service, auditSvc *audit.Service) *Service {
	return &Service{
		db:    db,
		repo:  repositories.NewPaymentPORepository(db),
		sec:   sec,
		audit: auditSvc,
	}
}

// SetDB rebinds the service and its repositories to an active database handle.
func (s *Service) SetDB(db *sql.DB) {
	s.db = db
	s.repo = repositories.NewPaymentPORepository(db)
}

// SetAttachmentsDir configures the sandboxed root directory for payment attachments.
func (s *Service) SetAttachmentsDir(dir string) {
	s.attachmentsDir = strings.TrimSpace(dir)
}

// CreatePurchaseOrder validates, creates a PO with line items and milestones, and logs an audit record.
func (s *Service) CreatePurchaseOrder(input models.PurchaseOrderInput) (models.PurchaseOrder, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.PurchaseOrder{}, err
	}

	po, err := s.repo.CreatePurchaseOrder(input)
	if err != nil {
		return models.PurchaseOrder{}, err
	}

	_ = s.audit.RecordTableAudit("purchase_orders", po.ID, "INSERT", sess.UserID, nil, po, nil)
	_ = s.audit.RecordUserActivity(sess.UserID, "purchase_order.create", "purchase_orders", po.ID, "SUCCESS", "INFO", map[string]any{
		"poNumber":    po.PONumber,
		"supplierId":  po.SupplierID,
		"totalAmount": po.TotalAmount,
		"currency":    po.Currency,
		"preset":      po.PaymentTermsPreset,
	})

	return po, nil
}

// GetPurchaseOrder retrieves a complete purchase order dossier.
func (s *Service) GetPurchaseOrder(id string) (models.PurchaseOrder, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return models.PurchaseOrder{}, err
	}
	return s.repo.GetPurchaseOrderByID(id)
}

// ListPurchaseOrders lists paginated purchase orders with search and filters.
func (s *Service) ListPurchaseOrders(req models.PurchaseOrderPageRequest) (models.PurchaseOrderPage, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return models.PurchaseOrderPage{}, err
	}
	return s.repo.ListPurchaseOrders(req)
}

// DeletePurchaseOrder soft deletes a PO if no payments exist.
func (s *Service) DeletePurchaseOrder(id string) error {
	sess, err := s.sec.RequirePermission(security.PermDataDelete)
	if err != nil {
		return err
	}

	if err := s.repo.DeletePurchaseOrder(id, sess.Username); err != nil {
		return err
	}

	_ = s.audit.RecordTableAudit("purchase_orders", id, "DELETE", sess.UserID, nil, nil, map[string]any{"softDelete": true})
	_ = s.audit.RecordUserActivity(sess.UserID, "purchase_order.delete", "purchase_orders", id, "SUCCESS", "INFO", map[string]any{
		"poId": id,
	})

	return nil
}

// CreatePayment processes a new payment voucher, records allocations, and updates milestones.
// Creating a PROCESSED payment directly requires payment.approve; DRAFT requires data.write.
func (s *Service) CreatePayment(input models.PaymentInput) (models.Payment, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.Payment{}, err
	}

	payType := strings.ToUpper(strings.TrimSpace(input.PaymentType))
	reqStatus := strings.ToUpper(strings.TrimSpace(input.Status))
	effectiveStatus := reqStatus
	if effectiveStatus == "" {
		if payType != "ADVANCE_ADJUSTMENT" && strings.TrimSpace(input.ReferenceNumber) == "" {
			effectiveStatus = "DRAFT"
		} else {
			effectiveStatus = "PROCESSED"
		}
	}
	if payType != "ADVANCE_ADJUSTMENT" && strings.TrimSpace(input.ReferenceNumber) == "" {
		effectiveStatus = "DRAFT"
	}
	if effectiveStatus == "PROCESSED" {
		if _, err := s.sec.RequirePermission(security.PermPaymentApprove); err != nil {
			return models.Payment{}, err
		}
	}

	pay, err := s.repo.CreatePayment(input, sess.Username)
	if err != nil {
		return models.Payment{}, err
	}

	_ = s.audit.RecordTableAudit("payments", pay.ID, "INSERT", sess.UserID, nil, pay, nil)
	_ = s.audit.RecordUserActivity(sess.UserID, "payment.create", "payments", pay.ID, "SUCCESS", "INFO", map[string]any{
		"voucherNumber": pay.VoucherNumber,
		"supplierId":    pay.SupplierID,
		"paymentType":   pay.PaymentType,
		"status":        pay.Status,
		"totalAmount":   pay.TotalAmount,
		"reference":     pay.ReferenceNumber,
	})

	return pay, nil
}

// UpdatePayment updates a DRAFT payment or (with payment.approve) metadata on a PROCESSED payment.
func (s *Service) UpdatePayment(input models.UpdatePaymentInput) (models.Payment, error) {
	existing, err := s.repo.GetPaymentByID(input.PaymentID)
	if err != nil {
		return models.Payment{}, err
	}

	var sess security.SessionInfo
	isApprover := false
	if existing.Status == "PROCESSED" {
		sess, err = s.sec.RequirePermission(security.PermPaymentApprove)
		if err != nil {
			return models.Payment{}, err
		}
		isApprover = true
	} else {
		sess, err = s.sec.RequirePermission(security.PermDataWrite)
		if err != nil {
			return models.Payment{}, err
		}
		if _, aErr := s.sec.RequirePermission(security.PermPaymentApprove); aErr == nil {
			isApprover = true
		}
	}

	updated, err := s.repo.UpdatePayment(input, sess.Username, isApprover)
	if err != nil {
		return models.Payment{}, err
	}

	_ = s.audit.RecordTableAudit("payments", updated.ID, "UPDATE", sess.UserID, existing, updated, nil)
	_ = s.audit.RecordUserActivity(sess.UserID, "payment.update", "payments", updated.ID, "SUCCESS", "INFO", map[string]any{
		"voucherNumber": updated.VoucherNumber,
		"status":        updated.Status,
	})

	return updated, nil
}

// ConfirmPayment promotes a DRAFT payment to PROCESSED with mandatory UTR and actual bank FX rate.
func (s *Service) ConfirmPayment(input models.ConfirmPaymentInput) (models.Payment, error) {
	sess, err := s.sec.RequirePermission(security.PermPaymentApprove)
	if err != nil {
		return models.Payment{}, err
	}
	before, _ := s.repo.GetPaymentByID(input.PaymentID)

	confirmed, err := s.repo.ConfirmPayment(input, sess.Username)
	if err != nil {
		return models.Payment{}, err
	}

	_ = s.audit.RecordTableAudit("payments", confirmed.ID, "UPDATE", sess.UserID, before, confirmed, map[string]any{"action": "confirm"})
	_ = s.audit.RecordUserActivity(sess.UserID, "payment.confirm", "payments", confirmed.ID, "SUCCESS", "INFO", map[string]any{
		"voucherNumber": confirmed.VoucherNumber,
		"reference":     confirmed.ReferenceNumber,
		"exchangeRate":  confirmed.ExchangeRate,
	})

	return confirmed, nil
}

// CancelPayment cancels a DRAFT or PROCESSED payment and releases allocated PO/invoice balances.
func (s *Service) CancelPayment(id, reason string) (models.Payment, error) {
	sess, err := s.sec.RequirePermission(security.PermPaymentApprove)
	if err != nil {
		return models.Payment{}, err
	}
	before, _ := s.repo.GetPaymentByID(id)

	cancelled, err := s.repo.CancelPayment(id, reason, sess.Username)
	if err != nil {
		return models.Payment{}, err
	}

	_ = s.audit.RecordTableAudit("payments", cancelled.ID, "UPDATE", sess.UserID, before, cancelled, map[string]any{"action": "cancel", "reason": reason})
	_ = s.audit.RecordUserActivity(sess.UserID, "payment.cancel", "payments", cancelled.ID, "SUCCESS", "INFO", map[string]any{
		"voucherNumber": cancelled.VoucherNumber,
		"reason":        reason,
	})

	return cancelled, nil
}

// GetPaymentSummary returns server-computed KPI counts and currency-grouped totals.
func (s *Service) GetPaymentSummary(req models.PaymentPageRequest) (models.PaymentSummary, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return models.PaymentSummary{}, err
	}
	return s.repo.GetPaymentSummary(req)
}

// ListCompanyBankAccounts returns configured corporate AD bank accounts.
func (s *Service) ListCompanyBankAccounts(includeInactive bool) ([]models.CompanyBankAccount, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	return s.repo.ListCompanyBankAccounts(includeInactive)
}

// SaveCompanyBankAccount creates or updates a corporate AD bank account.
func (s *Service) SaveCompanyBankAccount(input models.CompanyBankAccountInput) (models.CompanyBankAccount, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.CompanyBankAccount{}, err
	}
	acct, err := s.repo.SaveCompanyBankAccount(input)
	if err != nil {
		return models.CompanyBankAccount{}, err
	}
	_ = s.audit.RecordUserActivity(sess.UserID, "company_bank_account.save", "company_bank_accounts", acct.ID, "SUCCESS", "INFO", map[string]any{
		"bankName":  acct.BankName,
		"isDefault": acct.IsDefault,
	})
	return acct, nil
}

// DeleteCompanyBankAccount removes or deactivates a corporate AD bank account.
func (s *Service) DeleteCompanyBankAccount(id string) error {
	sess, err := s.sec.RequirePermission(security.PermDataDelete)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteCompanyBankAccount(id); err != nil {
		return err
	}
	_ = s.audit.RecordUserActivity(sess.UserID, "company_bank_account.delete", "company_bank_accounts", id, "SUCCESS", "INFO", nil)
	return nil
}

// CheckPOSameBankWarning checks if remitting via the selected AD bank differs from prior PO advances.
func (s *Service) CheckPOSameBankWarning(poIDs []string, bankAccountID, bankName string) ([]models.BankMismatchWarning, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	return s.repo.CheckPOSameBankWarning(poIDs, bankAccountID, bankName)
}

// GetPayment fetches a payment voucher with itemized allocations.
func (s *Service) GetPayment(id string) (models.Payment, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return models.Payment{}, err
	}
	return s.repo.GetPaymentByID(id)
}

// ListPayments returns paginated payment records.
func (s *Service) ListPayments(req models.PaymentPageRequest) (models.PaymentPage, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return models.PaymentPage{}, err
	}
	return s.repo.ListPayments(req)
}

// ListInvoicePaymentCandidates returns outstanding commercial invoices ready for fund distribution.
func (s *Service) ListInvoicePaymentCandidates(supplierID string) ([]models.InvoicePaymentCandidate, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	return s.repo.ListInvoicePaymentCandidates(supplierID)
}

// ListInvoicePaymentCandidatesWithOptions returns outstanding commercial invoices, optionally including excluded/sample shipments.
func (s *Service) ListInvoicePaymentCandidatesWithOptions(supplierID string, includeExcluded bool) ([]models.InvoicePaymentCandidate, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	return s.repo.ListInvoicePaymentCandidatesWithOptions(supplierID, includeExcluded)
}

// GetAdvanceReconciliation compares advance payments against commercial invoices with variance metrics.
func (s *Service) GetAdvanceReconciliation(supplierID string) ([]models.AdvanceReconciliationSummary, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	return s.repo.GetAdvanceReconciliation(supplierID)
}

// LinkInvoiceToPO establishes a cross-reference between an invoice and a purchase order.
func (s *Service) LinkInvoiceToPO(invoiceID, poID string) error {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return err
	}

	if err := s.repo.LinkInvoiceToPO(invoiceID, poID); err != nil {
		return err
	}

	_ = s.audit.RecordUserActivity(sess.UserID, "invoice.link_po", "invoices", invoiceID, "SUCCESS", "INFO", map[string]any{
		"invoiceId": invoiceID,
		"poId":      poID,
	})

	return nil
}

// GetMaterialTracking returns ordered vs advance-paid vs received quantity tracking for materials.
func (s *Service) GetMaterialTracking(supplierID, search string) ([]models.MaterialTrackingItem, models.MaterialTrackingSummary, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, models.MaterialTrackingSummary{}, err
	}
	return s.repo.GetMaterialTracking(supplierID, search)
}

// RecordMaterialReceipt logs inward material delivery against a PO line item.
func (s *Service) RecordMaterialReceipt(input models.MaterialReceiptInput) error {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return err
	}

	if err := s.repo.RecordMaterialReceipt(input); err != nil {
		return err
	}

	_ = s.audit.RecordUserActivity(sess.UserID, "material_receipt.create", "material_receipts", input.POLineItemID, "SUCCESS", "INFO", map[string]any{
		"poLineItemId": input.POLineItemID,
		"qtyReceived":  input.QuantityReceived,
		"receiptDate":  input.ReceiptDate,
	})

	return nil
}

// GeneratePaymentAnnexure compiles a formal payment annexure document.
func (s *Service) GeneratePaymentAnnexure(paymentID, companyName string) (models.PaymentAnnexure, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return models.PaymentAnnexure{}, err
	}
	return s.repo.GeneratePaymentAnnexure(paymentID, companyName)
}

// CreateApprovalBatch creates a consolidated Monthly Approval Batch with one DRAFT voucher per (Supplier, Currency).
func (s *Service) CreateApprovalBatch(input models.CreateApprovalBatchInput) (models.ApprovalBatch, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.ApprovalBatch{}, err
	}
	batch, err := s.repo.CreateApprovalBatch(input, sess.Username)
	if err != nil {
		return models.ApprovalBatch{}, err
	}
	_ = s.audit.RecordTableAudit("payment_approval_batches", batch.ID, "INSERT", sess.UserID, nil, batch, nil)
	_ = s.audit.RecordUserActivity(sess.UserID, "approval_batch.create", "payment_approval_batches", batch.ID, "SUCCESS", "INFO", map[string]any{
		"batchNumber":  batch.BatchNumber,
		"batchMonth":   batch.BatchMonth,
		"voucherCount": batch.VoucherCount,
		"invoiceCount": batch.InvoiceCount,
	})
	return batch, nil
}

// ListApprovalBatches lists all Monthly Approval Batches.
func (s *Service) ListApprovalBatches() ([]models.ApprovalBatch, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	return s.repo.ListApprovalBatches()
}

// GetApprovalBatchAnnexure compiles the consolidated multi-supplier approval annexure for a batch.
func (s *Service) GetApprovalBatchAnnexure(batchID string) (models.ApprovalBatchAnnexure, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return models.ApprovalBatchAnnexure{}, err
	}
	return s.repo.GetApprovalBatchAnnexure(batchID)
}

// ApproveApprovalBatch marks a Monthly Approval Batch as APPROVED (requires payment.approve).
func (s *Service) ApproveApprovalBatch(batchID string) (models.ApprovalBatch, error) {
	sess, err := s.sec.RequirePermission(security.PermPaymentApprove)
	if err != nil {
		return models.ApprovalBatch{}, err
	}
	batch, err := s.repo.ApproveApprovalBatch(batchID, sess.Username)
	if err != nil {
		return models.ApprovalBatch{}, err
	}
	_ = s.audit.RecordUserActivity(sess.UserID, "approval_batch.approve", "payment_approval_batches", batch.ID, "SUCCESS", "INFO", map[string]any{
		"batchNumber": batch.BatchNumber,
	})
	return batch, nil
}

// CancelApprovalBatch cancels a Monthly Approval Batch and its DRAFT vouchers (requires payment.approve).
func (s *Service) CancelApprovalBatch(batchID, reason string) (models.ApprovalBatch, error) {
	sess, err := s.sec.RequirePermission(security.PermPaymentApprove)
	if err != nil {
		return models.ApprovalBatch{}, err
	}
	batch, err := s.repo.CancelApprovalBatch(batchID, reason, sess.Username)
	if err != nil {
		return models.ApprovalBatch{}, err
	}
	_ = s.audit.RecordUserActivity(sess.UserID, "approval_batch.cancel", "payment_approval_batches", batch.ID, "SUCCESS", "INFO", map[string]any{
		"batchNumber": batch.BatchNumber,
		"reason":      reason,
	})
	return batch, nil
}

// ListAllPaymentsForRegister returns all matching payment vouchers for Payment Register export.
func (s *Service) ListAllPaymentsForRegister(req models.PaymentPageRequest) ([]models.Payment, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	return s.repo.ListAllPaymentsForRegister(req)
}

// SavePaymentAttachmentBase64 decodes and saves a payment document into the sandboxed attachmentsDir/payments folder.
func (s *Service) SavePaymentAttachmentBase64(paymentID, docType, fileName, mimeType, base64Data string) (models.PaymentAttachment, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.PaymentAttachment{}, err
	}
	if s.attachmentsDir == "" {
		return models.PaymentAttachment{}, errors.New("attachments directory is not configured")
	}
	pay, err := s.repo.GetPaymentByID(strings.TrimSpace(paymentID))
	if err != nil {
		return models.PaymentAttachment{}, err
	}

	raw := strings.TrimSpace(base64Data)
	if idx := strings.Index(raw, ","); idx >= 0 && strings.Contains(raw[:idx], ";base64") {
		raw = raw[idx+1:]
	}
	content, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return models.PaymentAttachment{}, errors.New("invalid base64 attachment payload")
	}
	if len(content) == 0 || len(content) > 25*1024*1024 {
		return models.PaymentAttachment{}, errors.New("attachment size must be between 1 byte and 25 MB")
	}

	baseName := filepath.Base(strings.TrimSpace(fileName))
	if baseName == "" || baseName == "." || baseName == ".." {
		baseName = "document.bin"
	}
	safeDocType := strings.ToUpper(strings.TrimSpace(docType))
	if safeDocType == "" {
		safeDocType = "OTHER"
	}

	safeFolder := strings.ReplaceAll(pay.ID, "..", "")
	safeDir := filepath.Join(s.attachmentsDir, "payments", safeFolder)
	if err := os.MkdirAll(safeDir, 0o700); err != nil {
		return models.PaymentAttachment{}, err
	}

	attID := "PATT-" + strings.ToUpper(uuid.NewString()[:8])
	relPath := filepath.Join("payments", safeFolder, attID+"_"+baseName)
	fullPath := filepath.Join(s.attachmentsDir, relPath)
	if err := os.WriteFile(fullPath, content, 0o600); err != nil {
		return models.PaymentAttachment{}, err
	}

	att := models.PaymentAttachment{
		ID:         attID,
		PaymentID:  pay.ID,
		DocType:    safeDocType,
		FileName:   baseName,
		FilePath:   relPath,
		MimeType:   strings.TrimSpace(mimeType),
		FileSize:   int64(len(content)),
		UploadedBy: sess.Username,
		UploadedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if err := s.repo.InsertPaymentAttachment(att); err != nil {
		_ = os.Remove(fullPath)
		return models.PaymentAttachment{}, err
	}

	_ = s.audit.RecordUserActivity(sess.UserID, "payment_attachment.create", "payment_attachments", att.ID, "SUCCESS", "INFO", map[string]any{
		"paymentId": pay.ID,
		"docType":   att.DocType,
		"fileName":  att.FileName,
	})
	return att, nil
}

// ListPaymentAttachments returns all attachments for a payment voucher.
func (s *Service) ListPaymentAttachments(paymentID string) ([]models.PaymentAttachment, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	return s.repo.ListPaymentAttachments(paymentID)
}

// ReadPaymentAttachmentBase64 reads a stored payment attachment safely from disk and returns base64 bytes.
func (s *Service) ReadPaymentAttachmentBase64(id string) (string, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return "", err
	}
	if s.attachmentsDir == "" {
		return "", errors.New("attachments directory is not configured")
	}
	att, err := s.repo.GetPaymentAttachmentByID(id)
	if err != nil {
		return "", err
	}
	root := filepath.Clean(s.attachmentsDir)
	full := filepath.Clean(filepath.Join(root, att.FilePath))
	if !strings.HasPrefix(full, root+string(filepath.Separator)) {
		return "", errors.New("invalid attachment path")
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(data), nil
}

// DeletePaymentAttachment deletes a payment attachment record and its underlying file.
func (s *Service) DeletePaymentAttachment(id string) error {
	sess, err := s.sec.RequirePermission(security.PermDataDelete)
	if err != nil {
		return err
	}
	att, err := s.repo.GetPaymentAttachmentByID(id)
	if err != nil {
		return err
	}
	if err := s.repo.DeletePaymentAttachment(id); err != nil {
		return err
	}
	if s.attachmentsDir != "" && strings.TrimSpace(att.FilePath) != "" {
		root := filepath.Clean(s.attachmentsDir)
		full := filepath.Clean(filepath.Join(root, att.FilePath))
		if strings.HasPrefix(full, root+string(filepath.Separator)) {
			_ = os.Remove(full)
		}
	}
	_ = s.audit.RecordUserActivity(sess.UserID, "payment_attachment.delete", "payment_attachments", id, "SUCCESS", "INFO", map[string]any{
		"paymentId": att.PaymentID,
		"fileName":  att.FileName,
	})
	return nil
}

// GetPaymentForexAnalysis returns realized FX gain/loss analysis for a payment voucher against BOE booking rates.
func (s *Service) GetPaymentForexAnalysis(paymentID string) (*models.PaymentForexAnalysis, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	return s.repo.GetPaymentForexAnalysis(paymentID)
}

// GetForexGainLossReport aggregates realized FX gain/loss across processed non-INR payment vouchers.
func (s *Service) GetForexGainLossReport(req models.PaymentPageRequest) (*models.ForexGainLossReport, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	return s.repo.GetForexGainLossReport(req)
}

// UpdateShipmentContractDueDate updates supplier contract due date and AD bank extended due date (Oct 2026 FEMA rules).
func (s *Service) UpdateShipmentContractDueDate(in models.UpdateShipmentDueDateInput) error {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return err
	}
	if err := s.repo.UpdateShipmentContractDueDate(in); err != nil {
		return err
	}
	_ = s.audit.RecordUserActivity(sess.UserID, "shipment.fema_due_date.update", "shipments", in.ShipmentID, "SUCCESS", "INFO", map[string]any{
		"contractDueDate":     in.ContractDueDate,
		"bankExtendedDueDate": in.BankExtendedDueDate,
	})
	return nil
}

// GetFEMAPaymentAgingMonitor returns unpaid import invoices tracked against contract/AD-bank due dates and open PO advances.
func (s *Service) GetFEMAPaymentAgingMonitor() (*models.FEMAAgingMonitorReport, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	return s.repo.GetFEMAPaymentAgingMonitor("")
}
