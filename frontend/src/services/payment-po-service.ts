import * as RawPaymentPOBindings from '../../bindings/github.com/janayuv/import-manager-next/backend/services/payment_po/service.js';
import { wrapServiceBindings } from '@/lib/rpc';
import type {
  AdvanceReconciliationSummary,
  ApprovalBatch,
  ApprovalBatchAnnexure,
  ApprovalBatchAnnexureRow,
  ApprovalBatchSkippedItem,
  ApprovalBatchSupplierSubtotal,
  BankMismatchWarning,
  CompanyBankAccount,
  CompanyBankAccountInput,
  ConfirmPaymentInput,
  CreateApprovalBatchInput,
  FEMAAgingMonitorReport,
  FEMAInvoiceAgingItem,
  FEMAOpenAdvanceItem,
  ForexGainLossReport,
  InvoicePaymentCandidate,
  MaterialReceiptInput,
  MaterialTrackingItem,
  MaterialTrackingSummary,
  Payment,
  PaymentAllocation,
  PaymentAllocationInput,
  PaymentAnnexure,
  PaymentAnnexureItem,
  PaymentAttachment,
  PaymentCurrencyTotal,
  PaymentForexAllocation,
  PaymentForexAnalysis,
  PaymentInput,
  PaymentPage,
  PaymentPageRequest,
  PaymentSummary,
  POLineItem,
  POLineItemInput,
  POMilestoneInput,
  POPaymentMilestone,
  PurchaseOrder,
  PurchaseOrderInput,
  PurchaseOrderPage,
  PurchaseOrderPageRequest,
  ReconciledInvoiceItem,
  UpdatePaymentInput,
  UpdateShipmentDueDateInput,
} from '../../bindings/github.com/janayuv/import-manager-next/backend/models/models.js';

export type {
  AdvanceReconciliationSummary,
  ApprovalBatch,
  ApprovalBatchAnnexure,
  ApprovalBatchAnnexureRow,
  ApprovalBatchSkippedItem,
  ApprovalBatchSupplierSubtotal,
  BankMismatchWarning,
  CompanyBankAccount,
  CompanyBankAccountInput,
  ConfirmPaymentInput,
  CreateApprovalBatchInput,
  FEMAAgingMonitorReport,
  FEMAInvoiceAgingItem,
  FEMAOpenAdvanceItem,
  ForexGainLossReport,
  InvoicePaymentCandidate,
  MaterialReceiptInput,
  MaterialTrackingItem,
  MaterialTrackingSummary,
  Payment,
  PaymentAllocation,
  PaymentAllocationInput,
  PaymentAnnexure,
  PaymentAnnexureItem,
  PaymentAttachment,
  PaymentCurrencyTotal,
  PaymentForexAllocation,
  PaymentForexAnalysis,
  PaymentInput,
  PaymentPage,
  PaymentPageRequest,
  PaymentSummary,
  POLineItem,
  POLineItemInput,
  POMilestoneInput,
  POPaymentMilestone,
  PurchaseOrder,
  PurchaseOrderInput,
  PurchaseOrderPage,
  PurchaseOrderPageRequest,
  ReconciledInvoiceItem,
  UpdatePaymentInput,
  UpdateShipmentDueDateInput,
};

const PaymentPOBindings = wrapServiceBindings(RawPaymentPOBindings);

export const paymentPOService = {
  // Purchase Orders
  createPurchaseOrder(input: PurchaseOrderInput): Promise<PurchaseOrder> {
    return PaymentPOBindings.CreatePurchaseOrder(input);
  },
  getPurchaseOrder(id: string): Promise<PurchaseOrder> {
    return PaymentPOBindings.GetPurchaseOrder(id);
  },
  listPurchaseOrders(req: PurchaseOrderPageRequest): Promise<PurchaseOrderPage> {
    return PaymentPOBindings.ListPurchaseOrders(req);
  },
  deletePurchaseOrder(id: string): Promise<void> {
    return PaymentPOBindings.DeletePurchaseOrder(id);
  },

  // Payments / Vouchers
  createPayment(input: PaymentInput): Promise<Payment> {
    return PaymentPOBindings.CreatePayment(input);
  },
  updatePayment(input: UpdatePaymentInput): Promise<Payment> {
    return PaymentPOBindings.UpdatePayment(input);
  },
  confirmPayment(input: ConfirmPaymentInput): Promise<Payment> {
    return PaymentPOBindings.ConfirmPayment(input);
  },
  cancelPayment(id: string, reason: string): Promise<Payment> {
    return PaymentPOBindings.CancelPayment(id, reason);
  },
  getPayment(id: string): Promise<Payment> {
    return PaymentPOBindings.GetPayment(id);
  },
  listPayments(req: PaymentPageRequest): Promise<PaymentPage> {
    return PaymentPOBindings.ListPayments(req);
  },
  getPaymentSummary(req: PaymentPageRequest): Promise<PaymentSummary> {
    return PaymentPOBindings.GetPaymentSummary(req);
  },
  listInvoiceCandidates(supplierId: string, includeExcluded = false): Promise<InvoicePaymentCandidate[]> {
    if (includeExcluded && typeof PaymentPOBindings.ListInvoicePaymentCandidatesWithOptions === 'function') {
      return PaymentPOBindings.ListInvoicePaymentCandidatesWithOptions(supplierId, true);
    }
    return PaymentPOBindings.ListInvoicePaymentCandidates(supplierId);
  },

  // Company AD Bank Accounts & FEMA Same-Bank Check
  listCompanyBankAccounts(includeInactive = false): Promise<CompanyBankAccount[]> {
    return PaymentPOBindings.ListCompanyBankAccounts(includeInactive).then((rows) => rows ?? []);
  },
  saveCompanyBankAccount(input: CompanyBankAccountInput): Promise<CompanyBankAccount> {
    return PaymentPOBindings.SaveCompanyBankAccount(input);
  },
  deleteCompanyBankAccount(id: string): Promise<void> {
    return PaymentPOBindings.DeleteCompanyBankAccount(id);
  },
  checkPOSameBankWarning(poIds: string[], bankAccountId: string, bankName: string): Promise<BankMismatchWarning[]> {
    return PaymentPOBindings.CheckPOSameBankWarning(poIds, bankAccountId, bankName).then((rows) => rows ?? []);
  },

  // Reconciliation
  getAdvanceReconciliation(supplierId: string): Promise<AdvanceReconciliationSummary[]> {
    return PaymentPOBindings.GetAdvanceReconciliation(supplierId);
  },
  linkInvoiceToPO(invoiceId: string, poId: string): Promise<void> {
    return PaymentPOBindings.LinkInvoiceToPO(invoiceId, poId);
  },

  // Material Tracking
  async getMaterialTracking(
    supplierId: string,
    search: string
  ): Promise<{ items: MaterialTrackingItem[]; summary: MaterialTrackingSummary }> {
    const [items, summary] = await PaymentPOBindings.GetMaterialTracking(supplierId, search);
    return { items, summary };
  },
  recordMaterialReceipt(input: MaterialReceiptInput): Promise<void> {
    return PaymentPOBindings.RecordMaterialReceipt(input);
  },

  // Payment Annexure
  generatePaymentAnnexure(paymentId: string, companyName: string): Promise<PaymentAnnexure> {
    return PaymentPOBindings.GeneratePaymentAnnexure(paymentId, companyName);
  },

  // Monthly Approval Batches
  createApprovalBatch(input: CreateApprovalBatchInput): Promise<ApprovalBatch> {
    return PaymentPOBindings.CreateApprovalBatch(input);
  },
  listApprovalBatches(): Promise<ApprovalBatch[]> {
    return PaymentPOBindings.ListApprovalBatches().then((rows) => rows ?? []);
  },
  getApprovalBatchAnnexure(batchId: string): Promise<ApprovalBatchAnnexure> {
    return PaymentPOBindings.GetApprovalBatchAnnexure(batchId);
  },
  approveApprovalBatch(batchId: string): Promise<ApprovalBatch> {
    return PaymentPOBindings.ApproveApprovalBatch(batchId);
  },
  cancelApprovalBatch(batchId: string, reason: string): Promise<ApprovalBatch> {
    return PaymentPOBindings.CancelApprovalBatch(batchId, reason);
  },

  // Payment Register & Attachments
  listAllPaymentsForRegister(req: PaymentPageRequest): Promise<Payment[]> {
    return PaymentPOBindings.ListAllPaymentsForRegister(req).then((rows) => rows ?? []);
  },
  savePaymentAttachmentBase64(
    paymentId: string,
    docType: string,
    fileName: string,
    mimeType: string,
    base64Data: string,
  ): Promise<PaymentAttachment> {
    return PaymentPOBindings.SavePaymentAttachmentBase64(paymentId, docType, fileName, mimeType, base64Data);
  },
  listPaymentAttachments(paymentId: string): Promise<PaymentAttachment[]> {
    return PaymentPOBindings.ListPaymentAttachments(paymentId).then((rows) => rows ?? []);
  },
  readPaymentAttachmentBase64(id: string): Promise<string> {
    return PaymentPOBindings.ReadPaymentAttachmentBase64(id);
  },
  deletePaymentAttachment(id: string): Promise<void> {
    return PaymentPOBindings.DeletePaymentAttachment(id);
  },

  // Phase 4: Realized Forex Gain/Loss & Oct 2026 FEMA Aging Monitor
  getPaymentForexAnalysis(paymentId: string): Promise<PaymentForexAnalysis | null> {
    return PaymentPOBindings.GetPaymentForexAnalysis(paymentId);
  },
  getForexGainLossReport(req: PaymentPageRequest): Promise<ForexGainLossReport | null> {
    return PaymentPOBindings.GetForexGainLossReport(req);
  },
  updateShipmentContractDueDate(input: UpdateShipmentDueDateInput): Promise<void> {
    return PaymentPOBindings.UpdateShipmentContractDueDate(input);
  },
  getFEMAPaymentAgingMonitor(): Promise<FEMAAgingMonitorReport | null> {
    return PaymentPOBindings.GetFEMAPaymentAgingMonitor();
  },
};
