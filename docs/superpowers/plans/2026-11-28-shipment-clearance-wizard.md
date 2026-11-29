# Shipment Clearance & Closure Wizard Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the Shipment Clearance & Closure Wizard (`shipment_wizard` Go service + Migration `0025` + React `/shipment-wizard` module) as a non-sequential, resumable lifecycle orchestrator integrated bidirectionally with Shipments, Invoices, BOE, Warehouse, Expenses, and Reports.

**Architecture:** Canonical domain tables (`shipments`, `invoices`, `boe_details`, `boe_calculations`, `boe_attachments`, `shipment_containers`, `expense_invoices`, `expenses`, `payment_allocations`) remain the sole source of truth for operational/financial data. Two lightweight orchestration tables (`shipment_clearance_workflows`, `shipment_clearance_activities`) store independent activity states (`PENDING`, `IN_PROGRESS`, `COMPLETED`, `OPTIONAL`, `BLOCKED`), blocker reasons, and active milestone focus, reconciled live on read against canonical records while mutations write through atomically via `transactions.WithinTx`.

**Tech Stack:** Go 1.26, Wails v3 (`v3.1.0`), SQLCipher (`go-sqlcipher/v4`), React 19, TypeScript, Vite, Tailwind CSS v4, Radix UI, Zod, Vitest.

**Spec:** [docs/superpowers/specs/2026-11-28-shipment-clearance-wizard-design.md](file:///d:/Import%20System/docs/superpowers/specs/2026-11-28-shipment-clearance-wizard-design.md)

## Global Constraints

- Strict 1-to-1 Shipment ↔ BOE (`shipments.boe_id` unique among active shipments; no multi-shipment BOE).
- Step 3 (`BOE First Copy`) captures BE Number, BE Date, optional Port/CHA/First Copy attachment, and Customs Duty Payment only; exchange rate, freight, EXW, interest, and item-wise duty calculation happen in Step 4 (`BOE Final Copy`).
- Supplier payments (`Payments & Annexures`) remain decoupled from `is_frozen = 1` and are excluded from Step 7 Freeze Readiness warnings.
- Freight & Liner charges in Step 4 are tracked operationally without auto-creating or cross-validating `expense_invoices` in Step 6.
- `shipment_clearance_workflows` and `shipment_clearance_activities` follow `ON DELETE CASCADE` on `shipments`; `shipments.boe_id` and `boe_attachments.boe_id` follow Migration `0013` FK delete-protection triggers and `ParentChildRegistry`.
- All backend reads require `PermDataRead`; all mutations require `PermDataWrite`; freeze/unfreeze respect shipment freeze permissions; all writes record `audit_log` + `user_activity_log`.
- Once `is_frozen = 1`, edits to shipment, containers, BOE, invoices, and expenses are blocked unless unfrozen; Step 7 permits freezing with `Pending`/`Blocked` operational items after explicit `confirmIncompleteFreeze: true`.

## Review Focus

- **Step 3 First Copy before Invoice Lines:** Saving BE Number + BE Date on a shipment with zero `invoices` or `invoice_line_items` must link `shipments.boe_id` cleanly without breaking `boe_entry.LoadShipmentContext` or `report_view`.
- **Duplicate `(be_number, be_date)` or 1:1 BOE conflict:** Attempting to link a `boe_details` record already claimed by another active shipment must return a clear validation error without mutating either shipment.
- **LCL / Air Warehouse routing without container rows:** Moving a shipment with zero `shipment_containers` rows to a warehouse must auto-provision `LOT-<shipment_id>-01` and show up in `WarehouseDwellMonitor`.
- **Bi-directional sync with pinned `OPTIONAL` / `BLOCKED` states:** Marking `FREIGHT_LINER_CHARGES` or `DELIVERY_ORDER` as `OPTIONAL` or `BLOCKED` must persist across app restarts and still flip to `COMPLETED` automatically if canonical data later proves completion (e.g., `do_status = 'RELEASED'`).
- **Frozen shipment edits from outside Wizard:** `boe.Service.Update`, `boe.Service.SaveAttachment`, `boe.Service.DeleteAttachment`, and all Wizard write endpoints must reject edits when the linked shipment has `is_frozen = 1`.

---

### Task 1: Migration `0025`, FK Delete Protection & Integrity Registries

**Files:**
- Create: `backend/database/migrations/sql/0025_shipment_clearance_wizard.sql`
- Modify: `backend/database/migrations/migrations_audit_test.go:25-60`
- Modify: `backend/database/integrity/dependency_guard.go:29-45`
- Modify: `backend/services/recycle_bin/service.go:76-131`
- Modify: `backend/services/database_management/service.go:75-86`
- Modify: `backend/database/transactions/attached_copy.go:46-70`
- Test: `backend/database/migrations/migrations_audit_test.go`, `backend/database/integrity/delete_protection_test.go`

**Interfaces:**
- Produces SQL tables: `shipment_clearance_workflows`, `shipment_clearance_activities`
- Produces SQL columns: `shipments` (`boe_id`, `forwarder_name`, `cha_name`, `do_number`, `do_release_date`, `do_status`, `freight_liner_charge_status`, `freight_liner_paid_date`, `freight_liner_notes`), `boe_details` (`boe_stage`, `first_copy_date`, `final_copy_date`, `ooc_date`), `boe_attachments` (`boe_id`, `doc_category`)
- Produces SQL triggers: `trg_prevent_delete_boe_detail_with_shipments`, `trg_prevent_delete_boe_detail_with_attachments`

- [ ] **Step 1: Write failing migration & FK delete protection tests**

In `backend/database/migrations/migrations_audit_test.go`, update the assertions to expect `CurrentVersion == 25` and `176` tables, and add a test `TestMigration0025_WizardSchemaAndBackfill` asserting the new `shipments`, `boe_details`, `boe_attachments` columns and `idx_shipments_active_boe_id` uniqueness.
In `backend/database/integrity/delete_protection_test.go`, add `TestBOEDetailDeleteProtectionForShipmentAndAttachments` asserting `DELETE FROM boe_details` aborts when referenced by `shipments.boe_id` or `boe_attachments.boe_id`, while `DELETE FROM shipments` (with no invoices/BOEs/containers/expenses) cascades to `shipment_clearance_workflows` and `shipment_clearance_activities`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/database/migrations/... ./backend/database/integrity/...`
Expected: FAIL (`expected 25 applied migrations, got 24` / missing tables & triggers).

- [ ] **Step 3: Create `backend/database/migrations/sql/0025_shipment_clearance_wizard.sql` and update integrity registries**

1. In `0025_shipment_clearance_wizard.sql`:
   - `ALTER TABLE shipments` adding `boe_id TEXT REFERENCES boe_details(id)`, `forwarder_name TEXT NOT NULL DEFAULT ''`, `cha_name TEXT NOT NULL DEFAULT ''`, `do_number TEXT NOT NULL DEFAULT ''`, `do_release_date TEXT NOT NULL DEFAULT ''`, `do_status TEXT NOT NULL DEFAULT 'PENDING'`, `freight_liner_charge_status TEXT NOT NULL DEFAULT 'PENDING'`, `freight_liner_paid_date TEXT NOT NULL DEFAULT ''`, `freight_liner_notes TEXT NOT NULL DEFAULT ''`.
   - Backfill `shipments.boe_id` from latest active `boe_calculations.boe_id` per `shipment_id`, ensuring at most one active shipment claims each `boe_id`, then create `CREATE UNIQUE INDEX IF NOT EXISTS idx_shipments_active_boe_id ON shipments(boe_id) WHERE boe_id IS NOT NULL AND deleted_at IS NULL`.
   - `ALTER TABLE boe_details` adding `boe_stage TEXT NOT NULL DEFAULT 'FIRST_COPY'`, `first_copy_date TEXT NOT NULL DEFAULT ''`, `final_copy_date TEXT NOT NULL DEFAULT ''`, `ooc_date TEXT NOT NULL DEFAULT ''`; backfill `boe_stage = 'FINAL_COPY'` where `COALESCE(duty_paid,0) > 0` and a linked shipment is `ready-dly`/`delivered` or has `customs_ooc_date != ''`.
   - `ALTER TABLE boe_attachments` adding `boe_id TEXT REFERENCES boe_details(id)` and `doc_category TEXT NOT NULL DEFAULT 'OTHER'`; backfill `boe_attachments.boe_id` from `boe_calculations.boe_id`.
   - `CREATE TABLE IF NOT EXISTS shipment_clearance_workflows` and `CREATE TABLE IF NOT EXISTS shipment_clearance_activities` with `ON DELETE CASCADE` FKs to `shipments` / `shipment_clearance_workflows` and partial unique index `idx_sca_active_workflow_activity ON shipment_clearance_activities(workflow_id, activity_code) WHERE deleted_at IS NULL`.
   - Create triggers `trg_prevent_delete_boe_detail_with_shipments` and `trg_prevent_delete_boe_detail_with_attachments`.
2. Update `ParentChildRegistry["boe_details"]` in `dependency_guard.go`, `recycle_bin/service.go`, and `database_management/service.go` to include `{ChildTable: "shipments", FKColumn: "boe_id"}` and `{ChildTable: "boe_attachments", FKColumn: "boe_id"}` (keeping `shipment_clearance_workflows`/`activities` out of blocking checks so they cascade cleanly with `shipments`).
3. Add `"shipment_clearance_workflows"` and `"shipment_clearance_activities"` after `"shipments"` in `attached_copy.go` `DefaultPriorityOrder`.

- [ ] **Step 4: Run migration & integrity tests to verify pass**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/database/migrations/... ./backend/database/integrity/... ./backend/services/recycle_bin/... ./backend/services/database_management/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/database/migrations/ backend/database/integrity/ backend/database/transactions/attached_copy.go backend/services/recycle_bin/ backend/services/database_management/
git commit -m "feat(db): add migration 0025 for shipment clearance wizard and 1:1 BOE links"
```

---

### Task 2: Extend Canonical Models, Repositories & Existing BOE/Shipment Services

**Files:**
- Modify: `backend/models/shipment_invoice.go:3-101`
- Modify: `backend/models/boe.go:3-40`
- Modify: `backend/repositories/shipment_repo.go:88-155,261-387,448-533`
- Modify: `backend/services/boe/service.go:69-380`
- Modify: `backend/services/boe_entry/service.go:68-222,552-728`
- Test: `backend/services/shipment/shipment_test.go`, `backend/services/boe/boe_test.go`, `backend/services/boe_entry/calculator_test.go`

**Interfaces:**
- Consumes: Migration `0025` columns on `shipments`, `boe_details`, `boe_attachments`
- Produces:
  - `models.Shipment` / `models.ShipmentInput` fields: `BOEID`, `ForwarderName`, `CHAName`, `DONumber`, `DOReleaseDate`, `DOStatus`, `FreightLinerChargeStatus`, `FreightLinerPaidDate`, `FreightLinerNotes`
  - `models.BOEDetail` / `models.BOEDetailInput` fields: `BOEStage`, `FirstCopyDate`, `FinalCopyDate`, `OOCDate`
  - `models.BOEAttachment` fields: `BOEID`, `DocCategory`
  - `boe.Service.ListAttachmentsByBOE(boeID string) ([]models.BOEAttachment, error)` and `boe.Service.SaveAttachmentWithCategory(calcID, boeID, docCategory, fileName string, content []byte) (models.BOEAttachment, error)`

- [ ] **Step 1: Write failing tests for extended fields, 1:1 BOE prefill, First Copy duty calc allowance, and frozen BOE lock**

1. In `backend/services/boe/boe_test.go`:
   - `TestUpdateAndAttachmentBlockedWhenLinkedShipmentFrozen`: link a `boe_details` via `shipments.boe_id`, freeze the shipment, assert `boe.Service.Update`, `SaveAttachment`, and `DeleteAttachment` fail with a frozen-shipment error.
   - `TestSaveAttachmentWithCategoryAndBOEID`: verify `SaveAttachmentWithCategory("", boeID, "FIRST_COPY", "first.pdf", bytes)` persists without `calcID` and `ListAttachmentsByBOE(boeID)` returns it.
2. In `backend/services/boe_entry/calculator_test.go`:
   - `TestLoadShipmentContextPrefillsBOEIDFromShipment` and `TestSaveCalculationAllowsAwaitingWhenDutyPaidZero`: set `shipments.boe_id` on a shipment with `duty_paid = 0`, verify `LoadShipmentContext` sets `Params.BOEID`, and `SaveCalculation` succeeds with status `"Awaiting BOE Data"` (while still blocking mismatch when `duty_paid > 0`).
3. In `backend/services/shipment/shipment_test.go`:
   - `TestShipmentDetailIncludesDirectBOELink`: set `shipments.boe_id` with no `boe_calculations` rows, verify `GetDetail` returns the linked BOE in `detail.BOEs`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/shipment/... ./backend/services/boe/... ./backend/services/boe_entry/...`
Expected: FAIL.

- [ ] **Step 3: Implement model, repository, and service extensions**

1. Update `models.Shipment`, `models.ShipmentInput`, and `ShipmentRepository` (`List`, `GetByID`, `Create`, `Update`, `scanShipmentRow`, `GetDetail` resolving BOE from both `shipments.boe_id` and `boe_calculations.boe_id`).
2. Update `models.BOEDetail`, `models.BOEDetailInput`, `models.BOEAttachment`, and `boe.Service` (`List`, `GetByID`, `Create`, `Update`, `ListAttachments`, `ListAttachmentsByBOE`, `SaveAttachment`, `SaveAttachmentWithCategory`, `DeleteAttachment`) enforcing linked shipment `is_frozen` check and `boe_stage`/`ooc_date` defaults.
3. Update `boe_entry.Service`:
   - `LoadShipmentContext`: pre-populate `Params.BOEID = sh.BOEID` when no saved `boe_calculations` exists.
   - `SaveCalculation`: when `boeID != ""` and `dutyPaid == 0`, allow saving as `"Awaiting BOE Data"` instead of mismatch-blocking; also sync `shipments.boe_id = boeID` inside the transaction (enforcing 1:1 guard if another shipment already holds `boeID`).

- [ ] **Step 4: Run tests to verify pass**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/shipment/... ./backend/services/boe/... ./backend/services/boe_entry/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/models/shipment_invoice.go backend/models/boe.go backend/repositories/shipment_repo.go backend/services/boe/ backend/services/boe_entry/ backend/services/shipment/
git commit -m "feat(backend): support 1:1 BOE links, First/Final BOE stages, DO fields, and frozen BOE guards"
```

---

### Task 3: `shipment_wizard` Models, Live Reconciliation Engine & Queue Service

**Files:**
- Create: `backend/models/shipment_wizard.go`
- Create: `backend/services/shipment_wizard/service.go`
- Create: `backend/services/shipment_wizard/wizard_test.go`

**Interfaces:**
- Consumes: `repositories.ShipmentRepository`, `repositories.InvoiceRepository`, `repositories.ContainerRepository`, `boe.Service`, `security.Service`, `audit.Service`
- Produces:
  - `models.ShipmentWizardSummary`, `models.ShipmentWizardState`, `models.WizardActivityState`, `models.WizardInvoiceRef`, `models.WizardPaymentRef`, `models.WizardBOERef`, `models.WizardExpenseRef`, `models.FreezeReadinessReport`
  - `shipment_wizard.NewService(db, sec, auditSvc, attachmentsDir)`
  - `(*Service).SetDB(db *sql.DB)`
  - `(*Service).ListWizardShipments(filter models.ShipmentWizardListFilter) ([]models.ShipmentWizardSummary, error)`
  - `(*Service).GetWizardState(shipmentID string) (models.ShipmentWizardState, error)`
  - `(*Service).SetActiveStep(shipmentID, stepKey string) error`
  - `(*Service).SetActivityStatus(req models.SetWizardActivityStatusRequest) (models.ShipmentWizardState, error)`

- [ ] **Step 1: Write failing tests for lazy provisioning, bi-directional reconciliation, pinned states, and queue filtering**

In `backend/services/shipment_wizard/wizard_test.go`, write:
1. `TestGetWizardState_LazilyProvisionsAndReconcilesExternalEdits`: create a shipment via `ShipmentRepository`, finalize an invoice, create a container in `IN_WAREHOUSE`, add an expense invoice; call `GetWizardState(sh.ID)` and assert `SUPPLIER_INVOICE == COMPLETED`, `COMMERCIAL_INVOICE_LINES == COMPLETED`, `CARGO_ROUTING_AND_DELIVERY == IN_PROGRESS`, `EXPENSES_ENTRY == COMPLETED`, `BOE_FIRST_COPY == PENDING`, and `SUPPLIER_PAYMENT` exists as informational only.
2. `TestSetActivityStatus_PinnedOptionalAndBlockedSurvivesRestart`: pin `FREIGHT_LINER_CHARGES` to `OPTIONAL` and `DELIVERY_ORDER` to `BLOCKED` with reason `"Awaiting liner debit note"`; re-instantiate `NewService` on the same DB and verify `GetWizardState` preserves `OPTIONAL`/`BLOCKED`, then set `do_status = 'RELEASED'` + `do_number = 'DO-123'` externally and verify `DELIVERY_ORDER` reconciles to `COMPLETED`.
3. `TestSetActiveStep_PersistsAcrossRestart`: call `SetActiveStep(sh.ID, "boe_first_copy")`, reload state, verify `CurrentStepKey == "boe_first_copy"`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/shipment_wizard/...`
Expected: FAIL (package/methods do not exist yet).

- [ ] **Step 3: Implement `backend/models/shipment_wizard.go` and read/reconcile methods in `backend/services/shipment_wizard/service.go`**

Define the 12 canonical activity definitions (`received_invoice`, `bl_awb`, `boe_first_copy`, `boe_final_copy`, `delivery_warehouse`, `expenses`, `freeze`), lazy workflow/activity provisioning inside `ensureWorkflowTx`, live canonical query hydration (`invoices`, `payment_allocations`, `boe_details`, `boe_calculations`, `boe_attachments`, `shipment_containers`, `expense_invoices`), and reconciliation rules matching Spec §6.2.A.

- [ ] **Step 4: Run tests to verify pass**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/shipment_wizard/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/models/shipment_wizard.go backend/services/shipment_wizard/
git commit -m "feat(wizard): add shipment_wizard models, queue listing, and live state reconciliation"
```

---

### Task 4: `shipment_wizard` Write-Through Mutations, Bootstrap Wiring & Wails Bindings

**Files:**
- Modify: `backend/services/shipment_wizard/service.go`
- Modify: `backend/services/shipment_wizard/wizard_test.go`
- Modify: `backend/app/bootstrap/bootstrap.go:52-92,166-200,366-446`
- Modify: `main.go:36-68`
- Generated: `frontend/bindings/...`

**Interfaces:**
- Produces on `shipment_wizard.Service`:
  - `SaveStepInvoiceHeader(req models.SaveWizardInvoiceHeaderRequest) (models.ShipmentWizardState, error)`
  - `SaveStepBLAWB(req models.SaveWizardBLAWBRequest) (models.ShipmentWizardState, error)`
  - `SaveStepBOEFirstCopy(req models.SaveWizardBOEFirstCopyRequest) (models.ShipmentWizardState, error)`
  - `UnlinkBOE(shipmentID string) (models.ShipmentWizardState, error)`
  - `SaveStepDutyPayment(req models.SaveWizardDutyPaymentRequest) (models.ShipmentWizardState, error)`
  - `SaveStepBOEFinalCopy(req models.SaveWizardBOEFinalCopyRequest) (models.ShipmentWizardState, error)`
  - `SaveStepFreightAndDO(req models.SaveWizardFreightAndDORequest) (models.ShipmentWizardState, error)`
  - `SaveStepDeliveryOrWarehouse(req models.SaveWizardDeliveryRequest) (models.ShipmentWizardState, error)`
  - `UploadBOEStageAttachment(shipmentID, docCategory, fileName, base64Content string) (models.BOEAttachment, error)`
  - `GetFreezeReadiness(shipmentID string) (models.FreezeReadinessReport, error)`
  - `FreezeShipment(req models.FreezeWizardRequest) (models.ShipmentWizardState, error)`
  - `UnfreezeShipment(shipmentID string) (models.ShipmentWizardState, error)`

- [ ] **Step 1: Write failing tests for all write-through steps, 1:1 BOE guard, Warehouse auto-lot, and Freeze confirmation**

In `backend/services/shipment_wizard/wizard_test.go`, add:
1. `TestEndToEndNonSequentialWizardAndFreezeWarning`:
   - `SaveStepInvoiceHeader` creates shipment (`SHP-001`) + workflow.
   - `SaveStepBOEFirstCopy` with **only** `beNumber` and `beDate` creates `boe_details` (`boe_stage='FIRST_COPY'`), sets `shipments.boe_id`, and transitions shipment status to `customs-clearance`.
   - Attempting to link the same `boe_id` to a second shipment fails with a 1:1 BOE conflict error.
   - `SaveStepDeliveryOrWarehouse` (`MOVE_TO_WAREHOUSE` on a shipment with zero containers) auto-creates `LOT-<id>-01`, sets `shipments.status = 'in-warehouse'`, and appears in `GetWarehouseDwellReport`; then `DISPATCH_FROM_WAREHOUSE` sets `delivered` and `date_of_delivery`.
   - `GetFreezeReadiness` excludes `SUPPLIER_PAYMENT` even when unpaid, lists unresolved operational/expense items, `FreezeShipment` without `ConfirmIncompleteFreeze` fails when unresolved items exist, and `FreezeShipment` with `ConfirmIncompleteFreeze: true` sets `is_frozen = 1` and blocks subsequent Wizard edits until unfrozen.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/shipment_wizard/...`
Expected: FAIL.

- [ ] **Step 3: Implement write-through methods, wire `bootstrap.go` & `main.go`, and regenerate Wails bindings**

1. Implement all write-through methods in `backend/services/shipment_wizard/service.go` using `transactions.WithinTx`, `is_frozen` checks, duplicate checks, and `audit.RecordTableAudit` / `RecordUserActivity`.
2. Add `ShipmentWizard *shipment_wizard.Service` to `bootstrap.Runtime`, initialize it in `bootstrap.Initialize`, rebind it in `SetDB` on company switch, and register `application.NewService(rt.ShipmentWizard)` in `main.go`.
3. Regenerate TS bindings: `wails3 generate bindings -ts ./...`.

- [ ] **Step 4: Run full Go backend test suite to verify pass**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./...`
Expected: PASS across all Go packages.

- [ ] **Step 5: Commit**

```bash
git add backend/services/shipment_wizard/ backend/app/bootstrap/bootstrap.go main.go frontend/bindings/
git commit -m "feat(wizard): implement write-through clearance mutations, bootstrap wiring, and TS bindings"
```

---

### Task 5: Frontend Service, Routing, Navigation & Wizard Shell + Queue

**Files:**
- Create: `frontend/src/services/shipment-wizard-service.ts`
- Create: `frontend/src/components/shipment-wizard/WizardMilestoneStepper.tsx`
- Create: `frontend/src/pages/ShipmentWizardPage.tsx`
- Modify: `frontend/src/App.tsx:14-86`
- Modify: `frontend/src/components/layout/AppShell.tsx:76-87`
- Modify: `frontend/src/pages/ShipmentsPage.tsx` (add "Open in Wizard" action button)
- Test: `frontend/src/pages/ShipmentWizard.test.tsx`

**Interfaces:**
- Consumes: Wails bindings for `backend/services/shipment_wizard/service.js` and `models.js`
- Produces: `shipmentWizardService`, `/shipment-wizard` route (`?shipmentId=...`), `WizardMilestoneStepper` component

- [ ] **Step 1: Write failing Vitest test for Wizard shell, queue resume, and non-sequential milestone navigation**

In `frontend/src/pages/ShipmentWizard.test.tsx`, mock `shipmentWizardService` + lookup services (`supplierService`, `optionsService`, `expenseService`) and test:
- Renders resumable shipment queue with progress badges, opens `?shipmentId=SHP-001` directly onto its saved `currentStepKey`, allows clicking Milestone 5 (`Delivery / Warehouse`) directly even when Milestones 2–4 are `PENDING`, and calls `setActiveStep`.

- [ ] **Step 2: Run frontend test to verify it fails**

Run: `cd frontend && npx vitest run src/pages/ShipmentWizard.test.tsx`
Expected: FAIL (`Cannot find module './ShipmentWizardPage'`).

- [ ] **Step 3: Implement `shipment-wizard-service.ts`, `WizardMilestoneStepper.tsx`, `ShipmentWizardPage.tsx`, routing & nav links**

1. Create `frontend/src/services/shipment-wizard-service.ts` exposing typed wrappers for all `shipment_wizard.Service` RPCs.
2. Create `WizardMilestoneStepper.tsx` displaying the 7 milestones (`1. Received Invoice`, `2. BL / AWB Details`, `3. BOE First Copy`, `4. BOE Final Copy & DO`, `5. Delivery / Warehouse`, `6. Expenses Entry`, `7. Freeze Shipment`), clickable in any order with live status pills (`Done`, `In Progress`, `Blocked`, `Optional`, `Pending`).
3. Create `ShipmentWizardPage.tsx` with:
   - Resumable Shipment Queue drawer/panel (filter by `All`, `In Progress`, `In Warehouse`, `DO Hold`, `Frozen`, plus `+ New Shipment` button).
   - Active Shipment Header (Supplier, Invoice No, Value, Shipment Status, Freeze Badge, Quick Activity Status Controls: `Mark Optional` / `Mark Blocked + Reason`).
   - Slot placeholders/panels wired to Task 6 step components.
4. Add `/shipment-wizard` route in `App.tsx`, `"Shipment Wizard"` link in `AppShell.tsx` (`Core Operations`), and `"Wizard"` icon/action in `ShipmentsPage.tsx`.

- [ ] **Step 4: Run Vitest & TypeScript check**

Run: `cd frontend && npm run type-check && npx vitest run src/pages/ShipmentWizard.test.tsx`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add frontend/src/services/shipment-wizard-service.ts frontend/src/components/shipment-wizard/WizardMilestoneStepper.tsx frontend/src/pages/ShipmentWizardPage.tsx frontend/src/pages/ShipmentWizard.test.tsx frontend/src/App.tsx frontend/src/components/layout/AppShell.tsx frontend/src/pages/ShipmentsPage.tsx
git commit -m "feat(frontend): add Shipment Wizard route, resumable queue, and 7-milestone stepper shell"
```

---

### Task 6: Frontend Step Panels (Steps 1–7), Embedded Expense Drawer & Freeze Confirmation Dialog

**Files:**
- Create: `frontend/src/components/shipment-wizard/StepInvoiceAndBlPanels.tsx`
- Create: `frontend/src/components/shipment-wizard/StepBoePanels.tsx`
- Create: `frontend/src/components/shipment-wizard/StepDeliveryExpensesFreezePanels.tsx`
- Modify: `frontend/src/pages/ShipmentWizardPage.tsx`
- Modify: `frontend/src/pages/ShipmentWizard.test.tsx`

**Interfaces:**
- Consumes: `shipmentWizardService`, `expenseService`, `boeService`, `supplierService`, `optionsService`, `ExpenseLinesGrid` (or quick expense modal reusing `calculateInvoiceLocal` + `expenseService.createInvoice`)
- Produces: Complete interactive panels for Milestones 1–7 + Step 7 Readiness & Confirmation Warning Dialog

- [ ] **Step 1: Expand `ShipmentWizard.test.tsx` with step panel & freeze warning assertions**

Add tests verifying:
1. **Step 3 (`BOE First Copy`):** Form only requires `BE Number` and `BE Date` (no exchange rate / freight / EXW / item calc fields) and saves via `saveStepBOEFirstCopy`; plus Customs Duty Payment inputs and First Copy upload button.
2. **Step 4 (`BOE Final Copy`):** Renders Final BOE Copy upload + OOC Date + **Open BOE Duty Calculation (`BOE Entry`)** summary & link + Freight/Liner & Delivery Order controls.
3. **Step 5 (`Delivery / Warehouse`):** Switching between `Direct Delivery` and `Move to Warehouse` shows warehouse name, gate-in date, free days, storage rate, and `Dispatch from Warehouse` when containers are `IN_WAREHOUSE`.
4. **Step 7 (`Freeze Shipment`):** Displays readiness checklist (without supplier payment blockers) and opens the **Confirmation Warning Dialog** listing unresolved `Pending`/`Blocked` items before calling `freezeShipment({ shipmentId, confirmIncompleteFreeze: true, overrideReason })`.

- [ ] **Step 2: Run Vitest to verify new tests fail**

Run: `cd frontend && npx vitest run src/pages/ShipmentWizard.test.tsx`
Expected: FAIL.

- [ ] **Step 3: Implement all 3 panel modules and wire into `ShipmentWizardPage.tsx`**

1. `StepInvoiceAndBlPanels.tsx`:
   - Step 1: Shipment Invoice header form + Commercial Invoice Lines status card (deep-link `/invoice-wizard?shipmentId=...`) + Supplier Payment read-only info card (deep-link `/payments`, explicitly labeled *Not required for Freeze*).
   - Step 2: BL/AWB details, Forwarder name, Vessel, ETD/ETA, and container rows manager.
2. `StepBoePanels.tsx`:
   - Step 3: BOE First Copy (BE Number, BE Date, optional Port/CHA, First Copy file upload, Unlink BOE) + Customs Duty Payment card (`paymentDate`, `dutyPaid`, `challanNumber`, `refId`, `transactionId`, Challan upload).
   - Step 4: BOE Final Copy (`finalCopyDate`, `oocDate`, Final Copy file upload) + **BOE Duty Calculation** card (shows saved `exchangeRate`, `freightCost`, `exwCost`, `interest`, `assessableTotal`, `customsDutyTotal` and launches `/boe-entry?shipmentId=...`) + Freight & Liner Charges card + Delivery Order (DO) Release card.
3. `StepDeliveryExpensesFreezePanels.tsx`:
   - Step 5: Direct Delivery vs Move to Warehouse + Dispatch from Warehouse actions + delivery date capture.
   - Step 6: Linked `expense_invoices` summary table + **Add Expense Bill** dialog (delegating to `expenseService.createInvoice` / `calculateInvoiceLocal`) + deep-link `/expenses?shipmentId=...`.
   - Step 7: Freeze Readiness summary + Confirmation Warning AlertDialog when pending/blocked items exist + Unfreeze button (for authorized roles).

- [ ] **Step 4: Run full frontend & backend verification**

Run:
`cd frontend && npm run type-check && npm test`
`go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./...`
Expected: PASS on all Go tests, TypeScript check, and Vitest suite.

- [ ] **Step 5: Commit**

```bash
git add frontend/src/components/shipment-wizard/ frontend/src/pages/ShipmentWizardPage.tsx frontend/src/pages/ShipmentWizard.test.tsx
git commit -m "feat(frontend): implement Shipment Wizard step panels 1-7, warehouse/expense flows, and freeze warning"
```
