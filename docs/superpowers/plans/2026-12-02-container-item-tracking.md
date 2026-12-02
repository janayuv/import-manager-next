# Container-Wise Item Tracking Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Enable users to define multiple containers (with size) when creating/editing a shipment, assign a container per commercial invoice line item, and track which items and quantities sit in each container/warehouse across `WarehouseDwellMonitor`, `ContainerMovementDialog`, `ShipmentsPage`, and `InvoicesPage`.

**Architecture:** Add a nullable `container_id` column on `invoice_line_items` referencing `shipment_containers(id)` (`ON DELETE SET NULL`), update `report_view` to aggregate `invoice_line_items` by `(invoice_id, item_id)` so multi-container split lines for the same part never double-count landed cost, hydrate `Items []ContainerItemSummary` on `ShipmentContainer` and `WarehouseDwellSummary`, and expose multi-container entry + line-item container selection + item visibility/search in the React frontend.

**Tech Stack:** Go 1.26, SQLite/SQLCipher, Wails v3, React 19, TypeScript, Tailwind CSS, Vitest, Testing Library.

**Spec:** `docs/superpowers/specs/2026-12-02-container-item-tracking-design.md`

## Global Constraints

- Exact schema invariant in `backend/database/migrations/migrations_audit_test.go`: `176` tables and `1` view (`report_view`) — no additional SQL views may be created, and migration version assertion updates from `26` to `27`.
- No extra packing-list columns (no rolls/packages count, weights per line, or CBM).
- `invoice_wizard.SaveInvoice` deletes and recreates `invoice_line_items`; every save from `InvoiceWizardPage` and `InvoicesPage` must preserve `containerId` on all lines.
- `ShipmentRepository.Update` must only sync `shipment_containers` when `SyncContainers` is explicitly `true`, preserving existing `IN_WAREHOUSE` / `DELIVERED` status and dates on matched containers.
- Soft-deleting or removing a container must clear `invoice_line_items.container_id = NULL` so no dangling references remain.
- Go tests must run with `-tags "json1,sqlite_fts5,sqlite_foreign_keys"` (matching `Taskfile.yml` / SQLCipher build tags).

## Review Focus

1. **Same `item_id` split across multiple containers in one invoice breaking Landed Cost (`report_view`)** — pinned in Task 1 (`TestMigration0027_ContainerItemTrackingAndReportViewParity`).
2. **Editing or re-saving an invoice (Draft -> Finalized, or editing/removing a single line in `InvoicesPage`) dropping `container_id` on untouched lines** — pinned in Task 2 (`wizard_test.go`) and Task 6 (`InvoiceContainerAssignment.test.tsx`).
3. **Editing a shipment or marking a shipment delivered wiping `IN_WAREHOUSE` status/dates, or leaving dangling `container_id` after container deletion** — pinned in Task 3 (`container_test.go`).
4. **Submitting a `containerId` belonging to a different shipment or soft-deleted container in `SaveInvoice`** — pinned in Task 2 (`wizard_test.go`).
5. **Searching by part number or item description in `WarehouseDwellMonitor` when containers have multiple items or zero items** — pinned in Task 7 (`WarehouseDwellMonitor.test.tsx`).

---

### Task 1: Database Migration `0027` & `report_view` Multi-Container Aggregation

**Files:**
- Create: `backend/database/migrations/sql/0027_container_item_tracking.sql`
- Modify: `backend/database/migrations/migrations_audit_test.go:25-27`
- Test: `backend/database/migrations/migrations_audit_test.go`

**Interfaces:**
- Produces:
  - `invoice_line_items.container_id` (`TEXT REFERENCES shipment_containers(id) ON DELETE SET NULL`)
  - Index `idx_invoice_line_items_container_id` on `invoice_line_items(container_id)`
  - Updated `report_view` with `invoice_item_totals` CTE grouping `invoice_line_items` by `(invoice_id, item_id)`

- [ ] **Step 1: Write the failing migration tests**

Add `TestMigration0027_ContainerItemTrackingAndReportViewParity` to `backend/database/migrations/migrations_audit_test.go` (and update `res.CurrentVersion != 27` in `TestReconciledAuthoritativeTableInventory`):
- Run migrations on an in-memory SQLite DB (`_foreign_keys=on`).
- Assert `invoice_line_items` has column `container_id` and `sqlite_schema` has index `idx_invoice_line_items_container_id`.
- Insert 1 supplier, 1 item (`PART-SPLIT`), 1 shipment (`SHP-SPLIT`), 2 containers (`CONT-1`, `CONT-2`), 1 invoice (`INV-SPLIT`) with **two** `invoice_line_items` rows for `PART-SPLIT` (`3456` @ `6016` on `CONT-1`, `3456` @ `6016` on `CONT-2`), plus 1 `boe_calculations` row for `PART-SPLIT` (`bcdValue: 1000`, `swsValue: 100`, `assessableValue: 50000`, `itemValueInr: 45000`).
- Query `SELECT COUNT(*), qty, bcd_amount, ldc_per_qty FROM report_view WHERE invoice_no = ...`: assert `COUNT(*) == 1`, `qty == 6912`, `bcd_amount == 1000` (not duplicated to 2 rows or 2000).

- [ ] **Step 2: Run test to verify it fails**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/database/migrations/... -v`
Expected: FAIL (`expected 27 applied migrations, got 26` / missing `container_id`).

- [ ] **Step 3: Create `backend/database/migrations/sql/0027_container_item_tracking.sql` and update `migrations_audit_test.go`**

In `0027_container_item_tracking.sql`:
- `ALTER TABLE invoice_line_items ADD COLUMN container_id TEXT REFERENCES shipment_containers(id) ON DELETE SET NULL;`
- `CREATE INDEX IF NOT EXISTS idx_invoice_line_items_container_id ON invoice_line_items(container_id);`
- `DROP VIEW IF EXISTS report_view;` and recreate `report_view` matching `0018_landed_cost_material_value.sql`, replacing the direct `JOIN invoice_line_items ili` with a CTE `invoice_item_totals` that sums `ili.quantity` and computes weighted `unit_price = CASE WHEN SUM(ili.quantity) > 0 THEN SUM(ili.quantity * ili.unit_price) / SUM(ili.quantity) ELSE MAX(ili.unit_price) END` grouped by `(ili.invoice_id, ili.item_id)` where `ili.deleted_at IS NULL`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/database/migrations/... ./backend/services/reports/... -v`
Expected: PASS (`TestReconciledAuthoritativeTableInventory`, `TestMigration0027_ContainerItemTrackingAndReportViewParity`, and existing report tests).

- [ ] **Step 5: Commit**

```bash
git add backend/database/migrations/sql/0027_container_item_tracking.sql backend/database/migrations/migrations_audit_test.go
git commit -m "feat(db): add container_id to invoice_line_items and aggregate split lines in report_view"
```

---

### Task 2: Backend Models, Invoice Line Container Persistence & Validation

**Files:**
- Modify: `backend/models/container.go:1-120`
- Modify: `backend/models/shipment_invoice.go:47-202`
- Modify: `backend/repositories/invoice_repo.go:124-162`
- Modify: `backend/services/invoice_wizard/service.go:189-277`
- Test: `backend/services/invoice_wizard/wizard_test.go`

**Interfaces:**
- Produces:
  - `models.ContainerItemSummary` (`ItemID`, `PartNumber`, `ItemDescription`, `Unit`, `Quantity float64`, `InvoiceID`, `InvoiceStatus`)
  - `models.ShipmentContainer.Items []ContainerItemSummary` (`json:"items,omitempty"`)
  - `models.WarehouseDwellSummary.Items []ContainerItemSummary` (`json:"items,omitempty"`)
  - `models.ShipmentInput.SyncContainers bool` (`json:"syncContainers,omitempty"`)
  - `models.InvoiceLineItem.ContainerID`, `ContainerNumber`, `ContainerSizeType`
  - `models.InvoiceLineInput.ContainerID`

- [ ] **Step 1: Write the failing test in `backend/services/invoice_wizard/wizard_test.go`**

Add `TestInvoiceWizardContainerAssignmentAndValidation(t *testing.T)`:
- Create shipment `sh1` with 2 containers (`CONT-A` `40FT`, `CONT-B` `20FT`) and a second shipment `sh2` with container `CONT-OTHER`.
- Save Draft invoice on `sh1` with 2 lines for the same `itemID`: Line 1 `qty=10, containerId=CONT-A.ID`, Line 2 `qty=5, containerId=CONT-B.ID`.
- Assert `GetDetail` returns 2 lines with `ContainerID`, `ContainerNumber`, `ContainerSizeType` hydrated (`CONT-A` `40FT`, `CONT-B` `20FT`).
- Re-save as Finalized preserving both `ContainerID`s and assert both survive; re-save Line 1 with `ContainerID=""` and assert Line 1 becomes unassigned (`""`) while Line 2 keeps `CONT-B`.
- Attempt `SaveInvoice` on `sh1` with `CONT-OTHER.ID` (from `sh2`) -> assert error (`does not belong to shipment`).
- Soft-delete `CONT-B` (`shipSvc.DeleteContainer(CONT-B.ID)`) and attempt `SaveInvoice` referencing `CONT-B.ID` -> assert validation error.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/invoice_wizard/... -run TestInvoiceWizardContainerAssignmentAndValidation -v`
Expected: FAIL (compile error: `ContainerID` undefined on `InvoiceLineInput` / `InvoiceLineItem`).

- [ ] **Step 3: Update models, `InvoiceRepository.GetDetail`, and `invoice_wizard.Service.SaveInvoice`**

- In `backend/models/container.go`: add `ContainerItemSummary` struct and `Items []ContainerItemSummary` on `ShipmentContainer` and `WarehouseDwellSummary`.
- In `backend/models/shipment_invoice.go`: add `SyncContainers bool` on `ShipmentInput`; add `ContainerID`, `ContainerNumber`, `ContainerSizeType` on `InvoiceLineItem`; add `ContainerID` on `InvoiceLineInput`.
- In `backend/repositories/invoice_repo.go` (`GetDetail`): `LEFT JOIN shipment_containers sc ON sc.id = ili.container_id AND sc.deleted_at IS NULL` and scan `COALESCE(sc.id, '')`, `COALESCE(sc.container_number, '')`, `COALESCE(sc.container_size_type, '')`.
- In `backend/services/invoice_wizard/service.go` (`SaveInvoice`): validate any non-empty `ln.ContainerID` exists in `shipment_containers` with `shipment_id = sh.ID AND deleted_at IS NULL`, and include `container_id` (`nil` when empty) in the `INSERT INTO invoice_line_items` statement.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/invoice_wizard/... ./backend/services/invoice/... -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/models/container.go backend/models/shipment_invoice.go backend/repositories/invoice_repo.go backend/services/invoice_wizard/service.go backend/services/invoice_wizard/wizard_test.go
git commit -m "feat(invoice): persist and validate containerId on invoice line items"
```

---

### Task 3: Backend Container Item Hydration, Safe Shipment Container Sync & Delete Cleanup

**Files:**
- Modify: `backend/repositories/container_repo.go:24-112,278-292,417-460`
- Modify: `backend/repositories/shipment_repo.go:336-446`
- Test: `backend/services/shipment/container_test.go`

**Interfaces:**
- Consumes: `invoice_line_items.container_id`, `models.ContainerItemSummary`, `models.ShipmentInput.SyncContainers`
- Produces:
  - `ContainerRepository.ListByShipment` (populates `c.Items`)
  - `ContainerRepository.ListWarehouseDwell` (populates `s.Items`)
  - `ContainerRepository.Delete` (clears `invoice_line_items.container_id = NULL` for deleted container)
  - `ShipmentRepository.Update` (syncs `in.Containers` when `in.SyncContainers == true`, preserving existing movement state and clearing `container_id` on removed containers)

- [ ] **Step 1: Write failing tests in `backend/services/shipment/container_test.go`**

Add `TestContainerItemHydrationSafeUpdateAndDeleteCleanup(t *testing.T)`:
- Create shipment with 2 containers (`C-1` `40FT`, `C-2` `20FT`), create 2 items (`P-1`, `P-2`), save an invoice assigning `P-1` (qty `100` across two lines `60` + `40`) to `C-1` and `P-2` (qty `50`) to `C-2`.
- Move `C-1` to warehouse (`MOVE_TO_WAREHOUSE`, `"Main CFS Warehouse"`).
- Assert `svc.ListContainers(sh.ID)` returns `C-1.Items` with 1 aggregated entry (`P-1`, qty `100`) and `C-2.Items` with `P-2` (qty `50`).
- Assert `svc.GetWarehouseDwellReport("active")` returns `C-1` with `Items` containing `P-1` (qty `100`).
- Call `svc.Update(sh.ID, ShipmentInput{..., SyncContainers: false})` (without `Containers`) -> assert `C-1` and `C-2` remain intact and `C-1` stays `IN_WAREHOUSE`.
- Call `svc.Update(sh.ID, ShipmentInput{..., SyncContainers: true, Containers: [C-1 updated size, new C-3 40FT]})` (omitting `C-2`) -> assert `C-1` keeps `IN_WAREHOUSE` and gate-in date, `C-3` is created, `C-2` is soft-deleted, and `P-2` invoice line now has `ContainerID == ""`.
- Call `svc.DeleteContainer(C-1.ID)` -> assert `P-1` invoice lines now have `ContainerID == ""`.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/shipment/... -run TestContainerItemHydrationSafeUpdateAndDeleteCleanup -v`
Expected: FAIL (`Items` empty / `SyncContainers` not implemented).

- [ ] **Step 3: Implement item hydration, `SyncContainers` upsert, and soft-delete cleanup**

- In `backend/repositories/container_repo.go`:
  - Add helper `loadContainerItemsMap(containerIDs []string) (map[string][]models.ContainerItemSummary, error)` querying `invoice_line_items` joined with `invoices` (`deleted_at IS NULL`) and `items` (`deleted_at IS NULL`), grouped by `(ili.container_id, ili.item_id, inv.id, inv.status)` summing `ili.quantity`, ordered by `i.part_number ASC`.
  - Call it in `ListByShipment` and `ListWarehouseDwell` (and `GetByID`).
  - In `Delete(id)`: wrap soft-delete + `UPDATE invoice_line_items SET container_id = NULL WHERE container_id = ? AND deleted_at IS NULL` in a transaction, then call `SyncShipmentRollupStatus`.
- In `backend/repositories/shipment_repo.go` (`Update`):
  - When `in.SyncContainers` is true, inside the transaction: upsert `in.Containers` matching existing active `shipment_containers` by `ID` or lowercase `ContainerNumber` (preserving `route_type`, `delivery_status`, `warehouse_name`, `gate_in_date`, `gate_out_date`, `date_of_delivery`, and charge fields on existing rows), insert new rows, soft-delete active rows omitted from `in.Containers`, clear `invoice_line_items.container_id = NULL` for those soft-deleted container IDs, and recompute `shipments.container_number` summary.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/shipment/... ./backend/services/shipment_wizard/... -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/repositories/container_repo.go backend/repositories/shipment_repo.go backend/services/shipment/container_test.go
git commit -m "feat(containers): hydrate stuffed items, safely sync containers on shipment edit, and clean up line links on delete"
```

---

### Task 4: Frontend TypeScript Models & Service Type Contracts

**Files:**
- Modify: `frontend/bindings/github.com/janayuv/import-manager-next/backend/models/models.ts`
- Modify: `frontend/src/services/shipment-invoice-service.ts:4-51`

**Interfaces:**
- Consumes: Go structs from Task 2 (`ContainerItemSummary`, `InvoiceLineItem`, `InvoiceLineInput`, `ShipmentContainer`, `WarehouseDwellSummary`, `ShipmentInput`)
- Produces: TS classes/exports `ContainerItemSummary` and updated fields (`containerId`, `containerNumber`, `containerSizeType`, `items`, `syncContainers`) exported from `@/services/shipment-invoice-service`.

- [ ] **Step 1: Regenerate or update Wails TS model bindings**

Check if `wails3` is available (`wails3 generate bindings -f '' -clean=true -ts ./...`); if not installed in the environment, update `frontend/bindings/github.com/janayuv/import-manager-next/backend/models/models.ts` for `ContainerItemSummary`, `InvoiceLineItem`, `InvoiceLineInput`, `ShipmentContainer`, `WarehouseDwellSummary`, and `ShipmentInput` matching Wails v3's generated class pattern, and re-export `ContainerItemSummary` in `frontend/src/services/shipment-invoice-service.ts`.

- [ ] **Step 2: Run TypeScript check to verify**

Run: `cd frontend && npm run type-check`
Expected: `tsc --noEmit` exits with code 0.

- [ ] **Step 3: Commit**

```bash
git add frontend/bindings/github.com/janayuv/import-manager-next/backend/models/models.ts frontend/src/services/shipment-invoice-service.ts
git commit -m "chore(bindings): expose container item tracking fields to frontend"
```

---

### Task 5: `ShipmentsPage` Multi-Container Create/Edit Repeater & Detail Stuffed-Items Display

**Files:**
- Modify: `frontend/src/pages/ShipmentsPage.tsx:427-522,1102-1106,1510-1555`
- Test: `frontend/src/pages/ShipmentsInvoices.test.tsx`

**Interfaces:**
- Consumes: `shipmentService.create`, `shipmentService.update`, `shipmentService.getDetail` (`containers` with `items`), `ShipmentInput.syncContainers`
- Produces: Multi-container repeater in Create/Edit Shipment form (Container No + Size `20FT`/`40FT`/`40FT_HC`/`45FT`/`LCL`/`AIR`) + `Items Stuffed` column in Shipment Detail drawer.

- [ ] **Step 1: Write failing tests in `frontend/src/pages/ShipmentsInvoices.test.tsx`**

Add tests verifying:
1. Creating a shipment allows clicking `+ Add Container` to add 2 containers (`WHLU5837201` `40FT`, `WHSU5683966` `20FT`) and submits `shipmentService.create` with `containers` array of length 2 and derived `containerNumber: "WHLU5837201, WHSU5683966"`.
2. Editing a shipment loads existing containers, warns/confirms when removing a container that has `items`, and submits `syncContainers: true`.
3. Shipment detail view renders stuffed items (`53297471 × 3456 KG`) under the container row.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd frontend && npx vitest run src/pages/ShipmentsInvoices.test.tsx`
Expected: FAIL (`+ Add Container` button not found).

- [ ] **Step 3: Implement multi-container repeater and detail item chips in `frontend/src/pages/ShipmentsPage.tsx`**

- Maintain `containerRows` state (`{ id?: string; containerNumber: string; containerSizeType: string; itemsCount?: number }[]`) in the Create/Edit Shipment dialog.
- In `openCreate`: reset `containerRows` to `[]` (or 1 empty row when user clicks `+ Add Container`); in `openEdit`: call `shipmentService.getDetail(sh.id)` to hydrate `containerRows` (falling back to comma-split `sh.containerNumber` if no container rows exist yet).
- Render Container Number input + Size `<Select>` (`20FT`, `40FT`, `40FT_HC`, `45FT`, `LCL`, `AIR`, default `40FT`) + Remove button (confirming if `itemsCount > 0`) + `+ Add Container` button.
- On submit (`onSubmit`), map non-empty `containerRows` into `payload.containers`, set `payload.syncContainers = true`, and derive `payload.containerNumber` as comma-separated container numbers.
- In the Shipment Detail `Shipment Containers & Lots` table, add an `Items Stuffed` column displaying `c.items` chips/lines (`partNumber × quantity unit`) or `—`.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd frontend && npx vitest run src/pages/ShipmentsInvoices.test.tsx`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add frontend/src/pages/ShipmentsPage.tsx frontend/src/pages/ShipmentsInvoices.test.tsx
git commit -m "feat(shipments-ui): add multi-container entry in shipment form and show stuffed items in detail view"
```

---

### Task 6: `InvoiceWizardPage` & `InvoicesPage` Container Selector on Line Items

**Files:**
- Modify: `frontend/src/pages/InvoiceWizardPage.tsx`
- Modify: `frontend/src/pages/InvoicesPage.tsx`
- Create/Modify: `frontend/src/pages/InvoiceContainerAssignment.test.tsx` (or extend `frontend/src/pages/ShipmentsInvoices.test.tsx`)

**Interfaces:**
- Consumes: `shipmentService.listContainers`, `invoiceWizardService.saveInvoice` (`InvoiceLineInput.containerId`), `invoiceService.getDetail` (`InvoiceLineItem.containerId`, `containerNumber`, `containerSizeType`)
- Produces: Container `<Select>` per line item in `InvoiceWizardPage` and `InvoicesPage`, plus `Container` column in `InvoicesPage` line table.

- [ ] **Step 1: Write failing tests in `frontend/src/pages/InvoiceContainerAssignment.test.tsx`**

Add tests verifying:
1. In `InvoiceWizardPage`, selecting a shipment with 2 containers (`WHLU5837201 40FT`, `WHSU5683966 40FT`), adding the same part twice, selecting `WHLU5837201` on line 1 and `WHSU5683966` on line 2, and clicking Save sends `lines[0].containerId` and `lines[1].containerId` in `saveInvoice`.
2. In `InvoicesPage`, viewing an invoice detail displays the `Container` badge on each line; editing Line 1's quantity preserves Line 2's `containerId` when calling `saveInvoice`, and allows changing Line 1's container via the Edit Line dialog's Container selector.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd frontend && npx vitest run src/pages/InvoiceContainerAssignment.test.tsx`
Expected: FAIL.

- [ ] **Step 3: Implement Container selector in `InvoiceWizardPage.tsx` and `InvoicesPage.tsx`**

- In `InvoiceWizardPage.tsx`:
  - Add `containerId?: string` to `WizardLine`.
  - Fetch `shipmentService.listContainers(selectedShipmentId)` whenever `selectedShipmentId` changes.
  - Add an optional default container selector next to item picker (so adding/pasting items pre-fills `containerId` if chosen) AND a **Container** `<Select>` column on every row in Step 2 (`Unassigned` + `${c.containerNumber} (${c.containerSizeType})`).
  - Preserve `containerId` in `loadDraftForEdit`, `localStorage` drafts, and `handleSubmit` (`lines.map(l => ({ ..., containerId: l.containerId || '' }))`).
- In `InvoicesPage.tsx`:
  - Fetch `shipmentService.listContainers(detail.invoice.shipmentId)` when `detail` loads.
  - Add a **Container** column in the line-items table showing `ln.containerNumber` (`ln.containerSizeType`) or `Unassigned`.
  - Add a **Container** `<Select>` in both the Edit Line Item dialog and Add Line Item dialog, and pass `containerId: l.containerId || ''` across Edit, Add, and Remove line-item `saveInvoice` payloads.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd frontend && npx vitest run src/pages/InvoiceContainerAssignment.test.tsx src/pages/ShipmentsInvoices.test.tsx`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add frontend/src/pages/InvoiceWizardPage.tsx frontend/src/pages/InvoicesPage.tsx frontend/src/pages/InvoiceContainerAssignment.test.tsx
git commit -m "feat(invoices-ui): select and display container per commercial invoice line item"
```

---

### Task 7: `WarehouseDwellMonitor` & `ContainerMovementDialog` Container Item Visibility & Search

**Files:**
- Modify: `frontend/src/components/shipment/WarehouseDwellMonitor.tsx:68-80,210-290`
- Modify: `frontend/src/components/shipment/ContainerMovementDialog.tsx`
- Test: `frontend/src/components/shipment/WarehouseDwellMonitor.test.tsx`
- Test: `frontend/src/components/shipment/ContainerMovementDialog.test.tsx`

**Interfaces:**
- Consumes: `WarehouseDwellSummary.items`, `ShipmentContainer.items`
- Produces: `Items` column + part-number/description search in `WarehouseDwellMonitor`; stuffed-items summary in `ContainerMovementDialog`.

- [ ] **Step 1: Write failing tests in `WarehouseDwellMonitor.test.tsx` and `ContainerMovementDialog.test.tsx`**

- In `WarehouseDwellMonitor.test.tsx`: mock `getWarehouseDwellReport` returning containers with `items: [{ itemId: 'I1', partNumber: '53297471', itemDescription: 'NONWOVEN FILTER', unit: 'KG', quantity: 3456, invoiceId: 'INV-1', invoiceStatus: 'Finalized' }]` and another container with empty `items: []`. Assert `53297471` and `3,456` / `3456 KG` render, and typing `53297471` or `NONWOVEN` in the search box filters to only the matching container without crashing on containers with empty `items`.
- In `ContainerMovementDialog.test.tsx`: include `items` on a mock container and assert the stuffed part number & quantity appear in the container row.

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd frontend && npx vitest run src/components/shipment/WarehouseDwellMonitor.test.tsx src/components/shipment/ContainerMovementDialog.test.tsx`
Expected: FAIL (`53297471` not rendered / search filter returns 0 rows).

- [ ] **Step 3: Update `WarehouseDwellMonitor.tsx` and `ContainerMovementDialog.tsx`**

- In `WarehouseDwellMonitor.tsx`:
  - Update `filtered` search predicate to also match `(item.items ?? []).some(it => it.partNumber.toLowerCase().includes(q) || it.itemDescription.toLowerCase().includes(q))`.
  - Add an `Items` `<TableHead>` + `<TableCell>` (updating empty/loading `colSpan` to `11`) rendering compact item lines/badges (`partNumber — quantity unit`, truncating cleanly with `+N more` if >3).
- In `ContainerMovementDialog.tsx`:
  - Render a compact `Items` summary under or alongside each container row showing `${it.partNumber} (${it.quantity} ${it.unit})` (or `No items assigned`).

- [ ] **Step 4: Run full verification suite**

Run:
- `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/...`
- `cd frontend && npm run type-check && npm test`
Expected: All backend tests, `tsc --noEmit`, and Vitest suite PASS.

- [ ] **Step 5: Commit**

```bash
git add frontend/src/components/shipment/WarehouseDwellMonitor.tsx frontend/src/components/shipment/ContainerMovementDialog.tsx frontend/src/components/shipment/WarehouseDwellMonitor.test.tsx frontend/src/components/shipment/ContainerMovementDialog.test.tsx
git commit -m "feat(warehouse-ui): display stuffed items and enable part search in warehouse monitor and container dialog"
```

---

## Self-Review Check

- **Spec coverage:** Every requirement in `docs/superpowers/specs/2026-12-02-container-item-tracking-design.md` maps directly to Tasks 1–7 (`0027` migration + `report_view` aggregation -> Task 1; models + `SaveInvoice` + `GetDetail` -> Task 2; `ContainerRepository` item hydration + `ShipmentRepository.Update` `SyncContainers` + soft-delete cleanup -> Task 3; TS bindings -> Task 4; `ShipmentsPage` multi-container & detail items -> Task 5; `InvoiceWizardPage` & `InvoicesPage` container selector -> Task 6; `WarehouseDwellMonitor` & `ContainerMovementDialog` -> Task 7).
- **Type consistency:** `containerId` (`ContainerID`), `containerNumber`, `containerSizeType`, `ContainerItemSummary` (`items`), and `syncContainers` (`SyncContainers`) match across Go models, TS bindings, services, and UI tasks.
- **Review Focus coverage:** All 5 high-risk failure modes have dedicated tests pinned in Tasks 1, 2, 3, 6, and 7.
