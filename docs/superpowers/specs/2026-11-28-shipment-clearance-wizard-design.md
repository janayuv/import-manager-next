# Shipment Clearance & Closure Wizard — Design Specification

**Date:** 2026-11-28  
**Status:** Ready for Approval  
**Target System:** Import Manager Next Generation (Go 1.26 + Wails v3 + SQLCipher + React 19 / TypeScript)

---

## 1. Intent & Why

Import clearance in real operations spans days or weeks across multiple external parties (Supplier, Freight Forwarder, Shipping Line, Customs/ICEGATE, CHA, Transporter, and Warehouse). Today, Import Manager Next has strong individual modules (`ShipmentsPage`, `InvoiceWizardPage`, `BOERegistryPage`, `BOEEntryPage`, `ContainerMovementDialog`, `WarehouseDwellMonitor`, `ExpensesPage`, `PaymentsPage`, and `LandedCostReportPage`), but no single central lifecycle controller per shipment.

**Objective:** Build a **Shipment Clearance & Closure Wizard** that acts as the central lifecycle controller for every shipment—saving independent progress across app restarts, supporting parallel/non-sequential timelines, and maintaining **one shipment, one central workflow, one consistent set of records** across all existing ERP modules and reports.

---

## 2. Goals, Non-Goals & Anti-Goals

### Goals
1. **Per-Shipment Persistent Workflow:** Each shipment maintains its own wizard progress, current stage focus, and per-activity statuses (`PENDING`, `IN_PROGRESS`, `COMPLETED`, `OPTIONAL`, `BLOCKED`) across restarts.
2. **Non-Sequential / Parallel Execution:** Users can complete, mark optional, or mark blocked any activity (e.g., Freight/Liner charges, DO release, BOE First Copy, BOE Final Copy, Warehouse routing, Expenses) independently of other steps' order.
3. **Bi-Directional Synchronization Without Duplication:**
   - Completing or editing a step in the Wizard creates/updates the canonical records in existing tables (`shipments`, `invoices`, `boe_details`, `boe_calculations`, `boe_attachments`, `shipment_containers`, `expense_invoices`, `payment_allocations`).
   - Updating data directly in existing modules (`ShipmentsPage`, `InvoiceWizardPage`, `BOEEntryPage`, `BOERegistryPage`, `ContainerMovementDialog`, `ExpensesPage`, `PaymentsPage`) automatically reflects in the Wizard via live derived reconciliation.
4. **Full Report Compatibility:** `Transit Tracker`, `Landed Cost Report` (`report_view`), `BOE Registry`, `Reconciled BOEs`, `WarehouseDwellMonitor`, and `Expense Reports` continue working without schema breakage or duplicate rows.
5. **Clear First Copy vs Final Copy Separation:**
   - **Step 3 (BOE First Copy):** Captures **BE Number**, **BE Date** (plus optional Port Location, CHA Name, First Copy file upload), and **Customs Duty Payment** (`paymentDate`, `dutyPaid`, `challanNumber`, `refId`, `transactionId`).
   - **Step 4 (BOE Final Copy + DO):** Captures **Final BOE Copy** & **OOC Date**, triggers/embeds **BOE Duty Calculation** (`exchangeRate`, `interest`, `freightCost`, `exwCost`, item-wise BCD/SWS/IGST calculation via `BOE Entry` once Final BOE is received), and tracks **Freight & Liner Charges** + **Delivery Order (DO)** release.
6. **Strict 1-to-1 Shipment ↔ BOE Mapping:** Enforce **one shipment, one BOE** (one active `boe_details` record linked per shipment, and one shipment per `boe_details`).
7. **Soft Freeze Guard:** Allow freezing (`is_frozen = 1`) at Step 7 even when some clearance activities are `PENDING` or `BLOCKED`, after displaying a clear **confirmation warning** listing unresolved items and logging the override in the audit trail. **Supplier Payments** are completely decoupled from shipment freeze.

### Non-Goals
- Multi-shipment consolidated BOEs (fixed 1-to-1 Shipment ↔ BOE).
- Coupling Supplier Payments (`Payments & Annexures`) to Shipment Freeze or Step 7 warnings (users pay suppliers on their own schedule).
- Replacing `InvoiceWizardPage` (line-item paste/creation), `BOEEntryPage` (HSN duty math & CBIC rate overrides), or `ExpensesPage` (multi-line paise/GST/TDS billing engine). The Wizard embeds/links to these engines and orchestrates their lifecycle rather than reimplementing their calculators.
- Forcing Freight & Liner payment tracking in Step 4 to automatically generate or cross-validate `expense_invoices` in Step 6. Expenses are entered freely whenever the user wants in Step 6.
- Modifying mobile companion (`mobile/`) sync protocols in this phase (SQLCipher schema stays backward-compatible with additive migrations).

### Anti-Goals (What Would Make This a Failure)
- Storing duplicate copies of invoice totals, BOE numbers, container dates, or expense amounts inside wizard tables (causes drift).
- Creating duplicate `shipments`, `boe_details`, `boe_calculations`, or `expense_invoices` rows when saving repeatedly from the Wizard.
- Requiring exchange rate, interest, freight, EXW, or item-wise duty calculation during Step 3 (BOE First Copy)—those belong to Step 4 (BOE Final Copy).
- Blocking or warning on shipment freeze because supplier payment is pending.

---

## 3. Constraints & Architectural Calls

1. **SQLCipher & Transactional Integrity:** All database changes must run via sequential migration `0025_shipment_clearance_wizard.sql` and atomic `transactions.WithinTx` writes.
2. **Freeze Lock Enforcement (`is_frozen = 1`):** Once frozen, edits to shipment, containers, BOE (`boe_details` & `boe_calculations`), commercial invoices, and expenses are blocked unless explicitly unfrozen (`ShipmentService.Unfreeze`).
   - **Supplier Payments Independence:** `Payments & Annexures` (`CreatePayment`, `LinkInvoiceToPO`) has **no lock or coupling** with `shipments.is_frozen`, and `SUPPLIER_PAYMENT` is informational-only (excluded from Step 7 Freeze Readiness warnings).
3. **Foreign Key & Delete / Recycle Bin Lifecycle (Follow Existing FK Rules):**
   - `shipment_clearance_workflows` (`shipment_id REFERENCES shipments(id) ON DELETE CASCADE`) and `shipment_clearance_activities` (`workflow_id REFERENCES shipment_clearance_workflows(id) ON DELETE CASCADE`, `shipment_id REFERENCES shipments(id) ON DELETE CASCADE`) cascade on `shipments` soft-delete, restore, and permanent purge so opening a shipment in the Wizard never blocks deleting an empty/unlinked shipment.
   - `shipments.boe_id REFERENCES boe_details(id)` and `boe_attachments.boe_id REFERENCES boe_details(id)` follow the repo's standard FK delete-protection pattern (Migration `0013` triggers + `ParentChildRegistry` in `dependency_guard.go` + `recycle_bin` + `database_management`): deleting a `boe_details` row is blocked if an active/linked `shipments`, `boe_calculations`, or `boe_attachments` row references it.
   - Add workflow tables to `attached_copy.go` (`DefaultPriorityOrder`).
4. **RBAC & Auditability:** All Wizard read methods require `PermDataRead`; all Wizard mutations require `PermDataWrite` (and freeze/unfreeze respect existing shipment freeze permissions). Every state change records both `audit_log` (`RecordTableAudit`) and `user_activity_log` (`RecordUserActivity`).
5. **Strict 1-to-1 Shipment ↔ BOE:**
   - **Direct `shipments.boe_id` Link:** Add nullable `boe_id TEXT REFERENCES boe_details(id)` directly on `shipments` (with partial unique index `WHERE boe_id IS NOT NULL AND deleted_at IS NULL`), kept in sync with `boe_calculations.boe_id`. This allows Step 3 (`BOE_FIRST_COPY`) to record BE No & BE Date **before** commercial invoice lines or Step 4 item-wise duty calculations exist, without inserting dummy `boe_calculations` rows or breaking `report_view` and `boe_entry.LoadShipmentContext`.
   - **Step 3 Defaults for `boe_details`:** When creating a First Copy from Step 3 with only `beNumber` and `beDate`, default `location` to `'INMAA4'` (if omitted), `total_assessment_value = 0`, `duty_amount = 0` so existing `NOT NULL` constraints on `boe_details` are satisfied cleanly until Step 4 Final BOE calculation/update.
   - **First Copy Duty Calculation Guard (`boe_entry.Service.SaveCalculation`):** When linked `boe_details.duty_paid == 0`, allow saving as `"Awaiting BOE Data"` instead of throwing a blocking mismatch error; enforce the ±₹1 `dutyPaid` check once `duty_paid > 0` (or when reconciling).
   - **Legacy Duplicate `boe_calculations` & Unlink:** If legacy data has >1 active `boe_calculations` row for a shipment, treat the latest active row (`ORDER BY created_at DESC, id DESC LIMIT 1`, matching `report_view`) as canonical. Step 3 supports **"Unlink / Change BOE"** while `is_frozen == 0`.

---

## 4. Approaches Considered

### Option A — Thin Workflow Orchestrator + Canonical Domain Tables *(Selected)*
- **Design:** Existing domain tables remain the single source of truth for commercial, customs, container/warehouse, payment, and expense data. Two lightweight tables (`shipment_clearance_workflows` and `shipment_clearance_activities`) store *only* workflow metadata (`status`, `blocker_reason`, `notes`, `active_step_key`, completion timestamps), plus minimal additive columns on `shipments` (DO/forwarder/CHA/`boe_id`) and `boe_details` / `boe_attachments` (First Copy vs Final Copy).
- **Trade-offs:** Slightly more backend reconciliation logic when loading a shipment's wizard state, because derived readiness from canonical tables is merged with persisted overrides (`OPTIONAL`, `BLOCKED`).
- **Why Selected:** Zero data duplication, immediate real-time consistency with all existing modules and reports, and full support for non-sequential `OPTIONAL`/`BLOCKED` tracking across multi-week restarts.

### Option B — Purely Derived State (No New Workflow Tables)
- **Trade-offs:** Cannot persist `OPTIONAL` vs `PENDING` vs `BLOCKED`, blocker reasons, manual completion notes, or last-opened wizard tab across restarts. Rejected.

### Option C — Wizard Staging Tables Copied on Freeze
- **Trade-offs:** Leaves `Transit Tracker`, `BOE Registry`, `WarehouseDwellMonitor`, and `Landed Cost Report` stale for weeks while cargo clears, and introduces duplicate-record bugs. Rejected.

---

## 5. Database Design & Relationships (Migration `0025`)

```mermaid
erDiagram
    shipments ||--o| shipment_clearance_workflows : "1:1 orchestration (ON DELETE CASCADE)"
    shipment_clearance_workflows ||--|{ shipment_clearance_activities : "1:N activity states (ON DELETE CASCADE)"
    shipments ||--o| boe_details : "1:1 via shipments.boe_id (FK protected)"
    shipments ||--o{ invoices : "1:N existing (FK protected)"
    shipments ||--o{ boe_calculations : "1:N (latest active canonical, FK protected)"
    boe_details ||--o{ boe_attachments : "First Copy / Final Copy / Challan docs (FK protected)"
    shipments ||--o{ shipment_containers : "1:N Direct / Warehouse routing (FK protected)"
    shipments ||--o{ expense_invoices : "1:N CHA / Freight / Liner bills (FK protected)"
    shipments ||--o{ payment_allocations : "1:N supplier payments (read-only ref)"
```

### 5.1 New Tables

#### `shipment_clearance_workflows`
1:1 controller row per shipment (lazily provisioned the first time a shipment is opened or created via the Wizard).
- `id TEXT PRIMARY KEY` (`SCW-<uuid8>`)
- `shipment_id TEXT NOT NULL UNIQUE REFERENCES shipments(id) ON DELETE CASCADE`
- `current_step_key TEXT NOT NULL DEFAULT 'received_invoice'` (last focused milestone for UI resume)
- `overall_status TEXT NOT NULL DEFAULT 'IN_PROGRESS'` (`IN_PROGRESS`, `READY_TO_FREEZE`, `FROZEN`)
- `freeze_override_confirmed INTEGER NOT NULL DEFAULT 0`
- `freeze_override_reason TEXT`
- `last_synced_at TEXT NOT NULL`
- `created_by TEXT`, `updated_by TEXT`
- `created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S', 'now', 'localtime'))`
- `updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S', 'now', 'localtime'))`
- `deleted_at TEXT`, `deleted_by TEXT`

#### `shipment_clearance_activities`
1:N independent activity rows per workflow.
- `id TEXT PRIMARY KEY` (`SCA-<uuid8>`)
- `workflow_id TEXT NOT NULL REFERENCES shipment_clearance_workflows(id) ON DELETE CASCADE`
- `shipment_id TEXT NOT NULL REFERENCES shipments(id) ON DELETE CASCADE`
- `milestone_key TEXT NOT NULL` (`received_invoice`, `bl_awb`, `boe_first_copy`, `boe_final_copy`, `delivery_warehouse`, `expenses`, `freeze`)
- `activity_code TEXT NOT NULL` (canonical activity identifier, see §6.1)
- `status TEXT NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING','IN_PROGRESS','COMPLETED','OPTIONAL','BLOCKED'))`
- `is_status_pinned INTEGER NOT NULL DEFAULT 0` (when `1`, user explicitly set `OPTIONAL`, `BLOCKED`, or manual override; auto-derivation respects pinned `OPTIONAL`/`BLOCKED` states)
- `blocker_reason TEXT`
- `notes TEXT`
- `completed_at TEXT`, `completed_by TEXT`
- `updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S', 'now', 'localtime'))`
- `updated_by TEXT`
- `deleted_at TEXT`, `deleted_by TEXT`
- Partial unique index: `UNIQUE(workflow_id, activity_code) WHERE deleted_at IS NULL`

### 5.2 Additive Extensions to Existing Tables

1. **`shipments` (BOE Link, Forwarder, CHA & Delivery Order metadata):**
   - `boe_id TEXT REFERENCES boe_details(id)` + partial unique index `idx_shipments_active_boe_id ON shipments(boe_id) WHERE boe_id IS NOT NULL AND deleted_at IS NULL` (enforces 1-to-1 Shipment ↔ BOE at the DB level).
   - `forwarder_name TEXT DEFAULT ''`
   - `cha_name TEXT DEFAULT ''`
   - `do_number TEXT DEFAULT ''`
   - `do_release_date TEXT DEFAULT ''`
   - `do_status TEXT NOT NULL DEFAULT 'PENDING'` (`PENDING`, `HOLD_CHARGES`, `RELEASED`, `NOT_REQUIRED`)
   - `freight_liner_charge_status TEXT NOT NULL DEFAULT 'PENDING'` (`PENDING`, `PAID`, `NOT_REQUIRED`)
   - `freight_liner_paid_date TEXT DEFAULT ''`
   - `freight_liner_notes TEXT DEFAULT ''`
   - *Backfill in migration `0025`:* Populate `shipments.boe_id` from the latest active `boe_calculations.boe_id` per `shipment_id` (assigning each `boe_id` to at most one shipment if any historical duplicate exists).

2. **`boe_details` (First Copy vs Final Copy lifecycle):**
   - `boe_stage TEXT NOT NULL DEFAULT 'FIRST_COPY'` (`FIRST_COPY`, `FINAL_COPY`)
   - `first_copy_date TEXT DEFAULT ''`
   - `final_copy_date TEXT DEFAULT ''`
   - `ooc_date TEXT DEFAULT ''` (Customs Out of Charge date; synced to `shipments.customs_ooc_date`)
   - *Backfill in migration `0025`:* Existing `boe_details` rows that already have `duty_paid > 0` and a linked shipment in `ready-dly`/`delivered` or with `customs_ooc_date != ''` backfill `boe_stage = 'FINAL_COPY'`.

3. **`boe_attachments` (First Copy / Final Copy / Challan categorization):**
   - Existing columns: `id`, `boe_calculation_id`, `file_name`, `file_path`, `uploaded_at`.
   - Additive columns:
     - `boe_id TEXT REFERENCES boe_details(id)`
     - `doc_category TEXT NOT NULL DEFAULT 'OTHER'` (`FIRST_COPY`, `FINAL_COPY`, `CHALLAN`, `DO_COPY`, `OTHER`)
   - *Query behavior:* Listing attachments for a shipment's BOE fetches rows matching `(boe_id = ? OR boe_calculation_id = ?)`, so both legacy `BOERegistryPage` uploads and Wizard First/Final Copy uploads work together seamlessly—even before a `boe_calculations` row exists.
   - *FK Protection Triggers (Migration `0025`):* `trg_prevent_delete_boe_detail_with_shipments` and `trg_prevent_delete_boe_detail_with_attachments` matching Migration `0013` conventions.

---

## 6. Workflow Design & Bi-Directional Synchronization

### 6.1 Seven Milestones & Twelve Independent Activities

The Wizard UI presents a **7-Milestone Top Stepper** (for quick navigation and visual orientation) and an **Independent Activity Board** where every activity can be opened, saved, marked `Optional`, or marked `Blocked` (with reason) in any order:

| # | Milestone | Activity Code | What It Captures & Syncs | Existing Module(s) Updated |
|---|---|---|---|---|
| **1** | **Received Invoice** | `SUPPLIER_INVOICE` | Create or select shipment (`supplierId`, `invoiceNumber`, `invoiceDate`, `invoiceValue`, `invoiceCurrency`, `incoterm`, `goodsCategory`) | `shipments` |
| **1** | *(Parallel)* | `COMMERCIAL_INVOICE_LINES` | Link / check commercial invoice lines (`Draft` or `Finalized`) via inline summary + deep-link to `InvoiceWizardPage` | `invoices`, `invoice_line_items` |
| **1** | *(Info-Only Ref)* | `SUPPLIER_PAYMENT` | Read-only display of linked PO & `payment_allocations` status (`PaymentsPage`). **Excluded from Freeze Readiness checks.** | `payment_allocations`, `purchase_orders` (read-only) |
| **2** | **BL / AWB Details** | `BL_AWB_DETAILS` | `shipmentMode`, `shipmentType`, `blAwbNumber` (HBL/MBL/AWB), `blAwbDate`, `forwarderName`, `vesselName`, `grossWeightKg`, `etd`, `eta`, container list (`shipment_containers`) | `shipments`, `shipment_containers` → **Transit Tracker** |
| **3** | **BOE First Copy** | `BOE_FIRST_COPY` | Enter **BE Number** & **BE Date** (plus optional Port Location & CHA Name) to create/link 1:1 `boe_details` (`boeStage='FIRST_COPY'`) + upload First Copy (`doc_category='FIRST_COPY'`) + set `shipments.boe_id` *(no exchange rate / freight / EXW / item duty calc required here)* | `shipments.boe_id`, `boe_details`, `boe_attachments` → **BOE Registry** |
| **3** | *(Parallel)* | `CUSTOMS_DUTY_PAYMENT` | Record `paymentDate`, `dutyPaid`, `challanNumber`, `refId`, `transactionId` on `boe_details` + optional Challan attachment (`doc_category='CHALLAN'`) | `boe_details`, `boe_attachments` |
| **4** | **BOE Final Copy & DO** | `BOE_FINAL_COPY` | Update `boe_details.boeStage = 'FINAL_COPY'`, `finalCopyDate`, `oocDate`, upload Final BOE Copy (`doc_category='FINAL_COPY'`), sync `shipments.customs_ooc_date`. Includes **BOE Duty Calculation** (`exchangeRate`, `interest`, `freightCost`, `exwCost`, item-wise duty calc via `BOEEntryPage` deep-link / embedded status) | `boe_details`, `boe_calculations`, `boe_attachments`, `shipments` → **BOE Entry**, **Reconciled BOEs**, **Landed Cost** |
| **4** | *(Parallel)* | `FREIGHT_LINER_CHARGES` | Track operational payment status (`PENDING` / `PAID` / `NOT_REQUIRED`), `freight_liner_paid_date`, `freight_liner_notes` *(no forced expense validation)* | `shipments` |
| **4** | *(Parallel)* | `DELIVERY_ORDER` | Track `doStatus` (`PENDING` / `HOLD_CHARGES` / `RELEASED` / `NOT_REQUIRED`), `doNumber`, `doReleaseDate` | `shipments` |
| **5** | **Delivery / Warehouse** | `CARGO_ROUTING_AND_DELIVERY` | Choose **Direct Factory Delivery** (`DIRECT_DELIVER`) OR **Move to Warehouse** (`MOVE_TO_WAREHOUSE` with warehouse name, `gateInDate`, `freeDaysAllowed`, `storageRatePerDay`) and later **Dispatch from Warehouse** (`DISPATCH_FROM_WAREHOUSE`) using `ContainerRepository.ProcessMovement`. Captures `dateOfDelivery` / `factoryDeliveryDate` | `shipment_containers`, `shipments` (`in-warehouse`, `partially-delivered`, `delivered`) → **WarehouseDwellMonitor** |
| **6** | **Expenses Entry** | `EXPENSES_ENTRY` | View all `expense_invoices` for this shipment (CHA bills, Freight/Liner bills, CFS, Warehouse, Reimbursements) + quick inline expense entry or deep-link to `ExpensesPage?shipmentId=...` | `expense_invoices`, `expenses`, `expense_allocation_ledger` → **Expense Reports**, **Landed Cost Report** |
| **7** | **All Done — Freeze** | `SHIPMENT_FREEZE` | Displays Readiness Summary (Completed / Optional / Pending / Blocked across operational & customs steps, excluding `SUPPLIER_PAYMENT`). Calls `ShipmentService.Freeze` (`is_frozen = 1`). If Pending/Blocked items exist, shows **Confirmation Warning Dialog** requiring explicit confirmation | `shipments.is_frozen` |

---

### 6.2 Bi-Directional Synchronization Rules

#### A. Read-Time Reconciliation (Existing Modules → Wizard)
Every time `GetWizardState(shipmentID)` runs, the backend loads canonical records (`shipments`, `invoices`, `payment_allocations`, `boe_details`, `boe_calculations`, `boe_attachments`, `shipment_containers`, `expense_invoices`) and computes **derived status** for each activity:
- `SUPPLIER_INVOICE`: `COMPLETED` if shipment exists with required supplier/invoice header.
- `COMMERCIAL_INVOICE_LINES`: `COMPLETED` if at least one `Finalized` invoice exists; `IN_PROGRESS` if a `Draft` invoice exists; else `PENDING`.
- `SUPPLIER_PAYMENT` *(informational)*: Derived from `PROCESSED` `payment_allocations` linked to `shipment_id` or its `invoices` (`COMPLETED` when >= `invoice_value`, `IN_PROGRESS` when > 0, else `PENDING`). Never included in Freeze Readiness blockers/warnings.
- `BL_AWB_DETAILS`: `COMPLETED` if `bl_awb_number != ''` and `bl_awb_date != ''`; `IN_PROGRESS` if vessel/ETD/ETA/forwarder started; else `PENDING`.
- `BOE_FIRST_COPY`: `COMPLETED` if linked `boe_details` (`shipments.boe_id` or `boe_calculations.boe_id`) has `be_number != ''` and `be_date != ''`; else `PENDING`.
- `CUSTOMS_DUTY_PAYMENT`: `COMPLETED` if linked `boe_details` has `duty_paid > 0` and (`challan_number != ''` or `payment_date != ''`); else `PENDING`.
- `BOE_FINAL_COPY`:
  - `COMPLETED` if linked `boe_details.boe_stage == 'FINAL_COPY'` (or `shipments.customs_ooc_date != ''` or `FINAL_COPY` attachment exists) AND (optionally) `boe_calculations` exists or user marked Final BOE complete.
  - `IN_PROGRESS` if Final Copy/OOC is recorded without item-wise `boe_calculations` yet (or vice versa), letting the user see whether item-wise duty calculation in `BOE Entry` is still pending!
  - else `PENDING`.
- `FREIGHT_LINER_CHARGES`: `COMPLETED` if `freight_liner_charge_status == 'PAID'`; `OPTIONAL` if `'NOT_REQUIRED'`; else `PENDING`.
- `DELIVERY_ORDER`: `COMPLETED` if `do_status == 'RELEASED'` (and `do_number != ''` or `do_release_date != ''`); `OPTIONAL` if `'NOT_REQUIRED'`; `BLOCKED` if `'HOLD_CHARGES'`; else `PENDING`.
- `CARGO_ROUTING_AND_DELIVERY`:
  - `COMPLETED` if `shipments.status == 'delivered'` or `date_of_delivery != ''` (and no containers remain `IN_WAREHOUSE`).
  - `IN_PROGRESS` if `shipments.status IN ('in-warehouse', 'partially-delivered')` or any container is `IN_WAREHOUSE` / `IN_TRANSIT`.
  - else `PENDING`.
- `EXPENSES_ENTRY`: `COMPLETED` if >= 1 active `expense_invoices` row exists for `shipment_id` (or user explicitly marked complete); else `PENDING`.
- `SHIPMENT_FREEZE`: `COMPLETED` if `shipments.is_frozen == 1`; else `PENDING`.

**Reconciliation Precedence:**
1. If canonical data proves an activity is **`COMPLETED`**, Wizard shows `COMPLETED` (and clears stale auto-pending state).
2. If the user explicitly pinned **`OPTIONAL`** or **`BLOCKED`** (with `is_status_pinned = 1`), that state is preserved unless canonical data is completed or the user unpins/changes it.

#### B. Write-Through Mutations (Wizard → Existing Modules)
- **Step 1 (Create/Update Shipment):** Calls `ShipmentRepository.Create` / `Update` (reusing duplicate `(supplier_id, invoice_number)` guard).
- **Step 2 (BL/AWB & Containers):** Updates `shipments` BL/forwarder/vessel/ETD/ETA fields and upserts `shipment_containers` without deleting existing container movement history.
- **Step 3 (BOE First Copy & Duty):**
  - Enforces 1:1 Shipment ↔ BOE: rejects linking a `boe_details` already claimed by another active shipment.
  - Creates/updates `boe_details` with `beNumber`, `beDate`, `location` (default `'INMAA4'`), `boeStage = 'FIRST_COPY'`, `firstCopyDate`, sets `shipments.boe_id`, and updates `boe_calculations.boe_id` if a calculation exists.
  - Records customs duty payment fields (`paymentDate`, `dutyPaid`, `challanNumber`, `refId`, `transactionId`) on the same `boe_details` row.
  - Updates `shipments.status` to `customs-clearance` if currently `docs-rcvd` or `in-transit`.
  - Supports **Unlink / Change BOE** while `is_frozen == 0`.
- **Step 4 (BOE Final Copy, Duty Calc, Freight/Liner, DO):**
  - Updating Final Copy sets `boe_details.boe_stage = 'FINAL_COPY'`, `final_copy_date`, `ooc_date`, and syncs `shipments.customs_ooc_date`.
  - Links directly to `/boe-entry?shipmentId=<id>` (and displays saved `boe_calculations` summary: `exchangeRate`, `freightCost`, `exwCost`, `interest`, `assessableTotal`, `customsDutyTotal`, `status`) so item-wise duty calculation happens cleanly after Final BOE arrives.
  - Updating Freight/Liner and DO updates `shipments` columns directly.
- **Step 5 (Delivery / Warehouse):**
  - If shipment has no `shipment_containers` rows yet (e.g., LCL or air shipment without container IDs), Wizard auto-provisions a default cargo lot (`LOT-<shipment_id>-01`) when routing to Warehouse so `WarehouseDwellMonitor` tracks it automatically.
  - Calls `ContainerRepository.ProcessMovement` (`DIRECT_DELIVER`, `MOVE_TO_WAREHOUSE`, `DISPATCH_FROM_WAREHOUSE`), which automatically syncs `shipments.status` (`in-warehouse`, `partially-delivered`, `delivered`) and `shipments.date_of_delivery` / `factory_delivery_date`.
- **Step 6 (Expenses Entry):**
  - Reads `expense_invoices` for `shipment_id` and delegates expense creation/editing to `expenses.Service` (preserving paise/basis-points precision, GST/TDS, CHA reimbursement, and `is_frozen` checks) via an embedded quick-create drawer or deep link to `/expenses?shipmentId=<id>`.
- **Step 7 (Freeze Shipment):**
  - Computes readiness breakdown (`completedCount`, `optionalCount`, `pendingItems`, `blockedItems`) across operational/customs/expense steps (excluding `SUPPLIER_PAYMENT`).
  - If `pendingItems.length > 0 || blockedItems.length > 0`, requires `confirmIncompleteFreeze: true` (after user confirms warning dialog) + optional `overrideReason`, then sets `shipments.is_frozen = 1`, updates `shipment_clearance_workflows.overall_status = 'FROZEN'`, and logs `shipment.freeze` with readiness metadata in `user_activity_log`.

#### C. Existing Module Guard Consistency
- `boe.Service.Update` and `boe.Service.SaveAttachment` / `DeleteAttachment` check whether the linked shipment has `is_frozen = 1` and block edits cleanly.
- `boe_entry.Service.LoadShipmentContext` pre-populates `Params.BOEID = sh.BOEID` when `shipments.boe_id` is set before a calculation exists, and `boe_entry.Service.SaveCalculation` syncs `shipments.boe_id` as well.

---

## 7. Backend & Frontend Architecture

### Backend (`backend/services/shipment_wizard/`)
- **New Model File:** `backend/models/shipment_wizard.go` (`ShipmentWizardSummary`, `ShipmentWizardState`, `WizardActivityState`, `SaveWizardStep*Request`, `SetActivityStatusRequest`, `FreezeWizardRequest`, `FreezeReadinessReport`).
- **New Service:** `backend/services/shipment_wizard/service.go` (plus `SetDB` for company switching, wired into `backend/app/bootstrap/bootstrap.go` and `main.go`).
  - `ListWizardShipments(filter)` — resumable queue showing every active shipment, its 7-milestone completion %, current step, warehouse/DO/BOE badges, and frozen state.
  - `GetWizardState(shipmentID)` — returns hydrated canonical data (shipment, invoices, payments ref, linked BOE, attachments, containers, expenses) + reconciled activity states.
  - `SaveStepInvoiceHeader(...)`, `SaveStepBLAWB(...)`, `SaveStepBOEFirstCopy(...)`, `LinkOrUnlinkBOE(...)`, `SaveStepDutyPayment(...)`, `SaveStepBOEFinalCopy(...)`, `SaveStepFreightAndDO(...)`, `SaveStepDeliveryOrWarehouse(...)`
  - `SetActivityStatus(...)`, `SetActiveStep(...)`
  - `GetFreezeReadiness(shipmentID)` & `FreezeShipment(req)`
- **Existing Service Adjustments:**
  - `backend/repositories/shipment_repo.go` + `backend/models/shipment_invoice.go`: include `boeId`, DO/Forwarder/CHA/Freight-Liner fields in `SELECT`/`INSERT`/`UPDATE`.
  - `backend/services/boe/service.go` + `backend/models/boe.go`: include `boeStage`, `firstCopyDate`, `finalCopyDate`, `oocDate`, `docCategory` (`boe_id` attachment queries), and `is_frozen` guard on linked shipment.
  - `backend/services/boe_entry/service.go`: pre-fill `BOEID` from `shipments.boe_id`, sync `shipments.boe_id` on save, and allow saving `"Awaiting BOE Data"` when linked `boe_details.duty_paid == 0`.
  - `backend/database/integrity/dependency_guard.go`, `backend/services/recycle_bin/service.go`, `backend/services/database_management/service.go`, `backend/database/transactions/attached_copy.go`: update FK dependency registries and table priority order per §3.3.

### Frontend (`frontend/src/`)
- **Navigation (`AppShell.tsx` & `App.tsx`):**
  - Add `/shipment-wizard` ("Shipment Wizard") in **Core Operations**.
  - Support `/shipment-wizard?shipmentId=<id>` so clicking **"Open in Wizard"** from `ShipmentsPage`, `TransitShipmentsPage`, or `BOERegistryPage` jumps directly to that shipment's active step.
- **Service Wrapper (`frontend/src/services/shipment-wizard-service.ts`):** Wails bindings for all `shipment_wizard.Service` methods + TypeScript interfaces.
- **UI Components (`frontend/src/components/shipment-wizard/` & `frontend/src/pages/ShipmentWizardPage.tsx`):**
  - **Left/Top Queue & Selector:** Search/filter shipments (`In Progress`, `In Warehouse`, `DO Hold`, `Ready to Freeze`, `Frozen`), or click **"+ New Shipment"** to start Step 1.
  - **7-Milestone Interactive Progress Strip:** Click any milestone at any time (non-sequential); shows live completion badges (`Done`, `In Progress`, `Blocked`, `Optional`, `Pending`).
  - **Step Panels (1–7):** Focused forms backed by existing services, live-linked summaries of related module data (Invoice Lines, PO Payments info-only, BOE Duty Calc in Step 4, Warehouse Dwell days, Expense Invoices total), and per-activity action bar (`Mark Completed`, `Mark Optional`, `Mark Blocked + Reason`).
  - **Step 7 Freeze Readiness & Confirmation Warning Dialog:** Explicit checklist highlighting any `Pending` or `Blocked` operational/customs/expense items with a confirmation dialog before locking `is_frozen = 1`.

---

## 8. What's Left to the Builder

- Exact visual layout polish (e.g., collapsible vs tabbed activity cards inside each milestone, Tailwind spacing, icon choices) matching existing `ShipmentsPage.tsx` and `InvoiceWizardPage.tsx` UI patterns.
- Implementing the quick-expense entry modal/drawer inside Step 6 by reusing `ExpenseLinesGrid` / `expenseService` components rather than duplicating calculation code.
- Writing Go unit/integration tests (`backend/services/shipment_wizard/wizard_test.go`) covering non-sequential step transitions, First Copy (`beNumber`/`beDate` only) → Final Copy (`BOE Entry` calc) flow, 1:1 BOE linkage & unlink, warehouse move/dispatch sync, FK delete protection, and freeze override confirmation, plus Vitest + Playwright/UI tests on the frontend.
