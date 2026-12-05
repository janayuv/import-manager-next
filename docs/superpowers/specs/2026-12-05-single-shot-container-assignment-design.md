# Single-Shot Container Assignment — Design Specification

**Date:** 2026-12-05
**Status:** Ready for Approval
**Target System:** Import Manager Next Generation (React 19 / TypeScript)

---

## 1. Intent & Why

Shipments often arrive with a single container carrying dozens of line items (e.g., 60+ items in Commercial Invoice Wizard `Step 2: Invoice Lines`). Today, `InvoiceWizardPage` only applies `Default Container` to *newly added* lines, and `InvoicesPage` / `GmailAgentPage` require assigning each line item's container individually—turning a single-container shipment into 60 repetitive dropdown clicks.

---

## 2. Design Details

### 2.1 Commercial Invoice Wizard (`frontend/src/pages/InvoiceWizardPage.tsx`)
1. **Auto-select single container:** When `containers.length === 1` for the active shipment and `defaultContainerId` is empty, automatically pre-select `containers[0].id` as `Default Container` so newly added and multi-line pasted items default to that container.
2. **One-shot bulk assign actions in Step 2:**
   - Beside `Default Container` (when `containers.length > 0 && lines.length > 0`), add:
     - **Assign to All (`N`):** Assigns all `lines` to the chosen `Default Container` (or automatically to `containers[0]` when `containers.length === 1` and `Default Container` was left `Unassigned`).
     - **Assign Unassigned (`K`):** Shown when at least 1 line is `Unassigned` and at least 1 line already has a container, assigning only unassigned lines without overwriting existing assignments.
   - Immediately calls `saveLocalDraft(next)` and displays a toast summary.

### 2.2 Invoices Detail Dialog (`frontend/src/pages/InvoicesPage.tsx`)
- When viewing a non-frozen invoice (`!detail.invoice.shipmentFrozen`) that has `containers.length > 0` and `(detail.lines ?? []).length > 0`, provide a compact **"Bulk Container Assign"** control (pre-selecting `containers[0]` when `containers.length === 1`) with an **Assign All Lines** button that updates all lines in a single `invoiceWizardService.saveInvoice` call (preserving precision and finalized/draft status).

### 2.3 Email AI Inbox Line Items (`frontend/src/pages/GmailAgentPage.tsx`)
- In the **Invoice Line Items** card, when `!isReadOnlyForm`, `form.lines.length > 0`, and `form.containers.some(c => c.containerNumber.trim() !== '')`:
  - Provide a compact container selector (auto-defaulting when there is 1 container) and **Assign All Lines** button to set `containerNumber` across all `form.lines` in one click.

---

## 3. Approaches Considered
- **Option A (Selected — UI-only bulk assign using existing save APIs):** Instant, zero backend/schema changes, reuses `saveLocalDraft` and `invoiceWizardService.saveInvoice`.
- **Option B (New backend bulk-update endpoint):** Unnecessary since `saveInvoice` already persists all lines atomically.

---

## 4. Verification Plan
- `npm run type-check`
- `npm test` with new Vitest cases in `InvoiceContainerAssignment.test.tsx` (single-container auto-default, 1-click Assign All in `InvoiceWizardPage`, and Assign All in `InvoicesPage`) and `GmailAgent.test.tsx`.
