# Container-Wise Item Tracking — Design Specification

**Date:** 2026-12-02  
**Status:** Ready for Approval  
**Target System:** Import Manager Next Generation (Go 1.26 + Wails v3 + SQLCipher + React 19 / TypeScript)

---

## 1. Intent & Why

In multi-container shipments, different containers can take different logistics paths after port clearance—for example, one container moves directly to the factory while another is buffered at a warehouse (`IN_WAREHOUSE`).

Today, `shipment_containers` tracks per-container status, warehouse name, gate-in/out dates, and dwell charges, while `invoice_line_items` tracks the shipment's items and quantities. Because there is no link between `invoice_line_items` and `shipment_containers`, users can see *which container* is sitting in a warehouse, but cannot see *which items and quantities* are inside that container.

**Objective:** Let users define a shipment's containers (number + size such as `20FT`, `40FT`) when creating/editing a shipment, select the container for each line item when entering commercial invoice items, and automatically track container-wise item locations across `WarehouseDwellMonitor`, `ContainerMovementDialog`, `ShipmentsPage`, and `InvoicesPage`.

---

## 2. Goals, Non-Goals & Anti-Goals

### Goals
1. **Multi-Container Entry at Shipment Creation & Edit:** Replace/upgrade the single `Container No` input in `ShipmentsPage` Create/Edit Shipment dialog with a multi-container list capturing **Container Number** and **Size/Type** (`20FT`, `40FT`, `40FT_HC`, `45FT`, `LCL`, `AIR`), while keeping existing `ShipmentWizardPage` Container Registry compatible.
2. **Container Selection on Invoice Line Items:** Add an optional **Container** selector (`containerId`) per line item in `InvoiceWizardPage` and `InvoicesPage` (populated from the shipment's registered containers). Support multiple invoice lines for the same `item_id` when the same part is split across containers (e.g., `53297471` — `3,456 KG` in Container 1 and `3,456 KG` in Container 2).
3. **Container-Wise Item Visibility & Search:** Surface the items and quantities inside each container in:
   - `WarehouseDwellMonitor` (display stuffed items per warehouse container + allow searching by part number or item description to locate stock in warehouses)
   - `ContainerMovementDialog` (show which items are inside each container before moving it to warehouse / direct delivery / dispatch)
   - `ShipmentsPage` Shipment Detail drawer (container table shows stuffed items)
   - `InvoicesPage` Invoice Detail table (line items show assigned container badge)
4. **Preserve Landed Cost Accuracy:** Ensure BOE/Landed Cost queries (`report_view`) remain exact when a single invoice contains multiple lines with the same `item_id` across different containers.

### Non-Goals
- **No extra packing-list attributes** per line or container (no rolls/package counts, marks/numbers, gross/net weight per line, or CBM).
- **No separate stuffing/allocation screen** or quantity-splitting popup—container assignment happens directly on invoice line items.
- **No partial-container item movement** (moving a subset of items out of a container while the container remains in the warehouse). Movement status stays at the container level (`PENDING`, `IN_WAREHOUSE`, `DELIVERED`).
- **No `mobile/` app UI or sync schema changes** in this phase (SQLite migration remains additive and backward-compatible).

### Anti-Goals (What Would Make This a Failure)
- Double-counting Landed Cost (`report_view`) when the same `item_id` appears on two container lines of the same commercial invoice.
- Wiping `shipment_containers` warehouse/delivery status, gate dates, or `invoice_line_items.container_id` links when editing a shipment or re-saving an invoice.
- Duplicating item quantities in a separate stuffing table that drifts out of sync with `invoice_line_items`.

---

## 3. Constraints & Codebase Findings

1. **Migration Audit Invariant (`backend/database/migrations/migrations_audit_test.go`):**
   - Asserts exact table count (`176` tables) and exact view count (`1` view named `report_view`), plus applied migration version.
   - Therefore, we **must not** create any additional SQL `VIEW`s; adding `container_id` to `invoice_line_items` and updating `report_view` keeps the schema at `176` tables and `1` view (and updates the expected migration version in `migrations_audit_test.go` from `26` to `27`).
2. **`InvoiceWizard.SaveInvoice` Rewrites Line Items (`backend/services/invoice_wizard/service.go`):**
   - `SaveInvoice` deletes and re-inserts `invoice_line_items` for the invoice inside a transaction.
   - Therefore, `container_id` must live on `invoice_line_items` and be sent in `InvoiceLineInput` on every save from both `InvoiceWizardPage` and `InvoicesPage` so edits never drop container assignments.
3. **`ShipmentRepository.Update` vs Container Lifecycle (`backend/repositories/shipment_repo.go`):**
   - Currently `ShipmentRepository.Create` inserts `in.Containers`, whereas `ShipmentRepository.Update` does not touch `shipment_containers`.
   - Callers such as `MarkDelivered` call `Update` without populating `Containers`. Therefore, container syncing on `Update` must be explicit (e.g. only when `SyncContainers: true` is set on `ShipmentInput`), and must use safe upsert semantics (matching existing containers by `id` or `container_number`, preserving warehouse/delivery history, and handling removed containers cleanly).
4. **`report_view` Multi-Line Join (`backend/database/migrations/sql/0018_landed_cost_material_value.sql`):**
   - Currently `report_view` joins `boe_calc_items` directly to `invoice_line_items` on `(inv.id, i.id)`, and computes `ldc_per_qty` using `ili.quantity`.
   - If an invoice has two lines for the same `item_id` (e.g., 3,456 KG in Container A and 3,456 KG in Container B), a direct join duplicates the BOE duty/expense row. `report_view` must aggregate `invoice_line_items` by `(inv.shipment_id, ili.invoice_id, ili.item_id)` (`SUM(ili.quantity)` and `SUM(ili.quantity * ili.unit_price)`) before joining.
5. **Container Deletion / Removal Safety:**
   - Because `shipment_containers` uses soft deletes (`deleted_at`), `ON DELETE SET NULL` alone does not fire on soft-delete.
   - On `ContainerRepository.Delete` (and when removing a container row during shipment edit), explicitly set `invoice_line_items.container_id = NULL` for active lines pointing to that soft-deleted container, and warn the user in the UI if items are currently assigned to that container before confirming removal.

---

## 4. Approaches Considered

### Approach A (Chosen): `container_id` Directly on `invoice_line_items`
- Add nullable `container_id` to `invoice_line_items` referencing `shipment_containers(id)`.
- Capture containers (`containerNumber` + `containerSizeType`) during Shipment creation/editing.
- Select `containerId` directly on each line item in `InvoiceWizardPage` and `InvoicesPage`.
- Update `report_view` to aggregate `invoice_line_items` per `(invoice_id, item_id)`.
- **Why chosen:** Matches the user's exact workflow ("create shipment with containers -> select container while adding invoice lines -> done"), matches real multi-container invoices 1:1, and avoids redundant tables or screens.

### Approach B (Rejected): Separate `container_items` Split Table
- Keep one combined line per `item_id` in `invoice_line_items` and store `(container_id, item_id, quantity)` in a separate mapping table edited via a split popup.
- **Why rejected:** Introduces extra UI friction and duplicate quantity state that has to be reconciled against invoice lines.

---

## 5. Detailed Design

### 5.1 Database Migration (`0027_container_item_tracking.sql`)
1. Alter `invoice_line_items`:
   - Add column `container_id TEXT REFERENCES shipment_containers(id) ON DELETE SET NULL`.
   - Add index `idx_invoice_line_items_container_id ON invoice_line_items(container_id)`.
2. Recreate `report_view`:
   - `DROP VIEW IF EXISTS report_view;`
   - Add an `invoice_item_agg` CTE grouping `invoice_line_items` (where `deleted_at IS NULL`) by `(inv.shipment_id, ili.invoice_id, ili.item_id)` to compute `total_quantity = SUM(ili.quantity)` and `weighted_unit_price = CASE WHEN SUM(ili.quantity) > 0 THEN SUM(ili.quantity * ili.unit_price) / SUM(ili.quantity) ELSE MAX(ili.unit_price) END`, plus `total_line_value = SUM(ili.quantity * ili.unit_price)`.
   - Use `invoice_item_agg` in `report_view` instead of raw `invoice_line_items` so multi-container split lines produce the exact same landed-cost math as a single combined line.

### 5.2 Backend Models (`backend/models/`)
- `models.InvoiceLineItem` (`shipment_invoice.go`):
  - Add `ContainerID string` (`json:"containerId,omitempty"`), `ContainerNumber string` (`json:"containerNumber,omitempty"`), `ContainerSizeType string` (`json:"containerSizeType,omitempty"`).
- `models.InvoiceLineInput` (`shipment_invoice.go`):
  - Add `ContainerID string` (`json:"containerId,omitempty"`).
- `models.ContainerItemSummary` (`container.go`):
  - Fields: `ItemID`, `PartNumber`, `ItemDescription`, `Unit`, `Quantity` (`float64`), `InvoiceID`, `InvoiceStatus`.
- `models.ShipmentContainer` & `models.WarehouseDwellSummary` (`container.go`):
  - Add `Items []ContainerItemSummary` (`json:"items,omitempty"`).
- `models.ShipmentInput` (`shipment_invoice.go`):
  - Add `SyncContainers bool` (`json:"syncContainers,omitempty"`) so callers updating shipments from the Shipment Edit dialog can safely sync `Containers []ShipmentContainerInput` without affecting callers that omit `Containers`.

### 5.3 Backend Services & Repositories
1. **Container Upsert & Soft-Delete Cleanup (`backend/repositories/container_repo.go` & `shipment_repo.go`):**
   - Extract/share a clean container-upsert helper so `ShipmentRepository.Update` (when `in.SyncContainers` is true) updates existing containers by `id` (or `containerNumber`), inserts new ones, soft-deletes removed ones, preserves `delivery_status` / warehouse dates on untouched containers, and updates `shipments.container_number` summary (`CONT1, CONT2`).
   - In `ContainerRepository.Delete` (and soft-delete during upsert), clear `UPDATE invoice_line_items SET container_id = NULL WHERE container_id = ? AND deleted_at IS NULL` so removed containers never leave dangling references.
   - In `ContainerRepository.ListByShipment` and `ContainerRepository.ListWarehouseDwell`, attach `Items []ContainerItemSummary` by querying active `invoice_line_items` joined with `invoices` (`deleted_at IS NULL`), `items`, and `shipment_containers` for the relevant container IDs. (Note: when the same `item_id` appears on multiple lines in the same container, either return each line or aggregate quantity per `(container_id, item_id, invoice_id)`—aggregating per `(container_id, item_id)` keeps container summaries clean.)
2. **Invoice Persistence & Validation (`backend/repositories/invoice_repo.go` & `backend/services/invoice_wizard/service.go`):**
   - `InvoiceRepository.GetDetail`: `LEFT JOIN shipment_containers sc ON sc.id = ili.container_id AND sc.deleted_at IS NULL` to populate `ContainerID`, `ContainerNumber`, and `ContainerSizeType` on each `InvoiceLineItem`.
   - `invoice_wizard.SaveInvoice`: for each line with non-empty `ContainerID`, verify the container exists on `sh.ID` with `deleted_at IS NULL` (return a validation error otherwise), and insert `container_id` (or `NULL` when empty) into `invoice_line_items`.
3. **Database Management / Backup / Recycle Bin (`backend/services/database_management/`, `backend/database/transactions/attached_copy.go`):**
   - Verify no hardcoded column lists on `invoice_line_items` break with the new nullable `container_id` column (add `container_id` to any explicit column projection if present).

### 5.4 Frontend Changes (`frontend/src/`)
1. **Types & Wails Bindings:**
   - Update TypeScript interfaces in `frontend/src/services/shipment-invoice-service.ts` and `frontend/src/services/invoice-wizard-service.ts` (plus generated Wails bindings or service wrappers) for `containerId`, `containerNumber`, `containerSizeType`, `ContainerItemSummary`, `items`, and `syncContainers`.
2. **`ShipmentsPage` Create & Edit Shipment Dialog:**
   - Replace the single `Container No` text input with a **Containers** repeater list:
     - Each row has **Container No** (uppercase trimmed) and **Size** (`20FT`, `40FT`, `40FT_HC`, `45FT`, `LCL`, `AIR`, default `40FT`) + Remove button, plus `+ Add Container` button.
     - Automatically derive `containerNumber` summary (`CONT1, CONT2`) on submit and pass `containers` + `syncContainers: true`.
     - In Edit mode, load `detail.containers` so existing container IDs and statuses are preserved; if removing a container that has linked `items`, show a confirmation prompt explaining those lines will become unassigned.
   - In the **Shipment Detail Drawer** (`Shipment Containers & Lots` table), display an **Items Stuffed** cell showing the linked parts & quantities (e.g. `53297471 × 3,456 KG`).
3. **`InvoiceWizardPage` (Step 2 — Line Items):**
   - When a shipment is selected, load its containers via `shipmentService.listContainers(selectedShipmentId)`.
   - Add a **Container** `<Select>` column in the Line Items table (and optional default container selector when adding/pasting items), listing `Unassigned` plus each shipment container as `{containerNumber} ({containerSizeType})`.
   - Include `containerId` in `WizardLine`, localStorage drafts, and `saveInvoice` payload.
   - If the shipment has no containers yet, display a gentle hint (still allowing `Unassigned` lines so LCL/Air or pre-container workflows never block).
4. **`InvoicesPage`:**
   - Display a **Container** badge/column in the Invoice Detail line-items table.
   - Add a **Container** `<Select>` in the Add Line Item and Edit Line Item dialogs (loaded from `shipmentService.listContainers(detail.invoice.shipmentId)`).
   - Ensure Edit, Add, and Remove line item actions all preserve `containerId` on every line passed to `invoiceWizardService.saveInvoice`.
5. **`WarehouseDwellMonitor` & `ContainerMovementDialog`:**
   - **`WarehouseDwellMonitor`:** Add an **Items** column showing the parts & quantities inside each warehouse container (e.g., compact list/badges `53297471 (3,456 KG)`), and extend the search filter to match `partNumber` and `itemDescription` in `container.items` so users can search any part number and immediately see which warehouse and container holds it.
   - **`ContainerMovementDialog`:** Show the linked items summary under each container row so operators know exactly what items they are moving to warehouse, delivering direct, or dispatching from warehouse.

---

## 6. What's Left to the Builder

- Exact Tailwind/table layout and chip truncation for long item lists inside container rows (e.g., show first 2–3 items + `+N more` tooltip/expand).
- Checking `frontend/bindings/` (whether Wails bindings are hand-maintained or regenerated via `wails3 generate bindings`) and updating `migrations_audit_test.go` version assertion to `27`.
- Writing Go unit/integration tests (migration `0027` + `report_view` multi-line landed-cost parity, `SaveInvoice` with `containerId`, `ContainerRepository` item hydration, `ShipmentRepository.Update` container sync) and Vitest frontend tests (`ShipmentsPage`, `InvoiceWizardPage`, `InvoicesPage`, `WarehouseDwellMonitor`, `ContainerMovementDialog`).
