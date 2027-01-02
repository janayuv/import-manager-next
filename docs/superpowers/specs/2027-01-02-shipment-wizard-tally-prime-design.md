# Shipment Clearance & Closure Wizard — Tally Prime Integration (Option A, No Payment)

**Date:** 2027-01-02  
**Status:** Approved

## Goal
Upgrade the Shipment Clearance & Closure Wizard from 7 milestones to 8 milestones by adding **Step 7: Tally Prime Push** (Shipment Purchase/BOE Vouchers + Expense Bills/CHA Reimbursements) right before **Step 8: All Done — Freeze**, integrating live Tally status reconciliation into Freeze Readiness, and removing payment from the wizard.

## Key Requirements
1. **8-Milestone Lifecycle:**
   1. `received_invoice` — Received Invoice
   2. `bl_awb` — BL / AWB Details
   3. `boe_first_copy` — BOE First Copy
   4. `boe_final_copy` — BOE Final Copy
   5. `delivery_warehouse` — Delivery / Warehouse
   6. `expenses` — Expenses Entry
   7. `tally_prime` — Tally Prime Push *(new)*
   8. `freeze` — All Done — Freeze

2. **No Payment in the Wizard:**
   - Retire `SUPPLIER_PAYMENT` from `shipment_clearance_activities` (automatically soft-deleted for existing workflows in `ensureWorkflowTx`).
   - Remove the Step 1 `Supplier Payment (Informational)` card and `Payments` / `SupplierPaymentPaid` / `SupplierPaymentPending` / `SupplierPaymentStatus` fields from wizard state and Freeze Readiness.
   - Omit Tally Payment Vouchers from Step 7.
   - Keep Step 3 `CUSTOMS_DUTY_PAYMENT` (ICEGATE Customs Duty Payment & Challan) as part of BOE clearance.

3. **Step 7 Canonical Activities & Live Reconciliation:**
   - `TALLY_SHIPMENT_VOUCHERS` ("Tally Shipment Vouchers"):
     - `BLOCKED` if `INVOICE` or `BOE` status in `tally_voucher_logs` is `UNKNOWN` or `INCIDENT` (with automatic blocker reason).
     - `COMPLETED` if both `INVOICE` and `BOE` are `PUSHED` or `MANUAL_DONE`.
     - `IN_PROGRESS` if either is `PUSHED`, `MANUAL_DONE`, `XML_EXPORTED`, `PUSHING`, or `FAILED`.
     - `PENDING` otherwise.
   - `TALLY_EXPENSE_VOUCHERS` ("Tally Expense Vouchers"):
     - `PENDING` if the shipment has 0 active `expense_invoices`.
     - `BLOCKED` if any required entry (`EXPENSE_BILL`, plus `EXPENSE_CHA_REIMB` when `IsPaidByClearingAgent`) in `tally_expense_logs` is `UNKNOWN` or `INCIDENT` (with automatic blocker reason).
     - `COMPLETED` if `TotalExpenseVouchers > 0 && CompletedExpenseVouchers == TotalExpenseVouchers`.
     - `IN_PROGRESS` if any required entry is `PUSHED`, `MANUAL_DONE`, `XML_EXPORTED`, `PUSHING`, or `FAILED`.
     - `PENDING` otherwise.
   - Both activities participate in Step 8 Freeze Readiness (unpushed items warn before Freeze, still overridable with a reason or pinnable as `OPTIONAL`).

4. **Step 7 UI & RBAC:**
   - Reuses `TallyVoucherPreviewDialog`, `TallyExpensePreviewDialog`, and `TallyBatchExpensePreviewDialog`.
   - Calls `tallyService.listEligibleExpenseInvoices('')` to preserve cross-shipment CHA group ordering (`chaGroupIndex`/`chaGroupCount`, `findUnselectedEarlierChaMembers`) before filtering to `state.shipment.id`.
   - Handles ineligible shipments (no BOE/calc/logs yet) with a guidance card linking to Step 4 (`boe_final_copy`), and 0-expense shipments with an empty state linking to Step 6 (`expenses`).
   - Users without `tally.push` permission see read-only Tally status and can inspect previews, with batch selection/push controls disabled.
   - Frozen shipments lock activity pinning while allowing Tally status inspection and Tally preview/push dialogs.
