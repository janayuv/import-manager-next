# Tally Manual Done, Delivery-Ready Gating & Entry Finished Table Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add `MANUAL_DONE` tracking (mark & undo for Invoice/BOE/Both), delivery-done readiness/push gating (`require_delivery_for_push`), a **Delivered only** & **Hide finished** toggle on **Shipment Voucher Queue**, and a separate **Entry Finished Shipments** table.

**Architecture:** Extend `tally_voucher_logs` via migration `0033` to support `'MANUAL_DONE'` inside both the `status` CHECK constraint and the `idx_tally_active_push` unique lock index, and add `require_delivery_for_push` (default `1`) to `tally_settings`. Centralize delivery-completion logic (`IsShipmentDeliveryDone`) and active-lock status sets in `backend/services/tally`, expose `MarkManualEntryDone` and `UndoManualEntryDone` through `ControlService`, regenerate Wails TypeScript bindings, and update the React Tally pages and dialogs.

**Tech Stack:** Go 1.26, Wails v3, SQLCipher (`go-sqlcipher/v4`), React 19, TypeScript 5.8, Tailwind CSS, Vitest + Testing Library.

**Spec:** `docs/superpowers/specs/2026-12-17-tally-manual-done-and-delivery-queue-design.md` (Revision 2)

## Global Constraints

- Migration `0033_tally_manual_done_and_delivery_gate.sql` must preserve all existing rows in `tally_voucher_logs` via explicit column-list copy and recreate both `idx_tally_active_push` and `idx_tally_logs_shipment`.
- All Go tests using SQLCipher/migrations must be run with `-tags "json1,sqlite_fts5,sqlite_foreign_keys"`.
- New mutating methods (`MarkManualEntryDone`, `UndoManualEntryDone`) must require `tally.push` permission, must NOT be added to `readOnlyAllowedMethods` in `readonly_guard_dev.go`, and MUST be added to `tallyReadOnlyBlockedMethods` in `readonly_guard_test.go`.
- `MarkManualEntryDone` is never gated on delivery completion or BOE reconciliation.
- `Require delivery done before Ready / Push` (`require_delivery_for_push`) defaults to `true` (`1`) and gates queue eligibility, preview eligibility, and safety Check 1 (blocking both Push and XML Export when ON and undelivered).
- `MANUAL_DONE` entries must lock against XML Export, Live Push, and Check 5 adoption everywhere active locks are checked, and `VerifyPushStatus` must explicitly reject `MANUAL_DONE`.
- Locked/in-flight rows (`PUSHING`, `PUSHED`, `MANUAL_DONE`, `XML_EXPORTED`, `UNKNOWN`, `INCIDENT`) must remain visible under the **Delivered only** toggle even if undelivered.

## Review Focus

- **`BOTH` partial-failure atomicity (Task 3):** Calling `MarkManualEntryDone` with `entryKind: "BOTH"` when one entry is free and the other is `PUSHING`/`UNKNOWN`/`INCIDENT` must fail the entire operation and insert zero rows or audit logs.
- **Unreconciled / undelivered manual entry with optional fields (Task 3):** Calling `MarkManualEntryDone` on a shipment with no BOE link, no `boe_calculations` row, no delivery date, and blank `voucherDate`/`tallyVoucherNumber` must succeed cleanly with `source_hash = ""` and no false drift.
- **`MANUAL_DONE` alongside prior `XML_EXPORTED` (Task 3):** Marking an entry `MANUAL_DONE` when an `XML_EXPORTED` row already exists must succeed, preserve the `XML_EXPORTED` history row, rank `MANUAL_DONE` ahead of `XML_EXPORTED` in `batchLoadRankedTallyLogs`, and block Check 5 adoption / push until `UndoManualEntryDone`.
- **`Delivered only` visibility with locked vs unlocked logs (Task 6):** With **Delivered only** ON, an undelivered shipment with only `RESET`/`FAILED` logs is hidden, whereas an undelivered shipment with `MANUAL_DONE`, `PUSHED`, `XML_EXPORTED`, `UNKNOWN`, or `INCIDENT` remains visible.
- **Explicit `false` persistence for `requireDeliveryForPush` (Task 2 & Task 5):** Saving `TallySettingsInput` with `requireDeliveryForPush: false` must persist `0` (not revert to default `1`), and immediately unblock `EvaluateEligibilityWithDelivery` and Check 1.

---

### Task 1: SQLite Migration `0033_tally_manual_done_and_delivery_gate.sql` & Migration Tests

**Files:**
- Create: `backend/database/migrations/sql/0033_tally_manual_done_and_delivery_gate.sql`
- Modify: `backend/database/migrations/tally_migration_test.go`
- Modify: `backend/database/migrations/runner_test.go:32-52`
- Modify: `backend/database/migrations/migrations_audit_test.go:25-27`
- Modify: `backend/app/bootstrap/bootstrap_test.go:22-24`

**Interfaces:**
- Produces: Schema v33 with `tally_voucher_logs.status CHECK (status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','FAILED','XML_EXPORTED','RESET','MANUAL_DONE'))`, `idx_tally_active_push` including `'MANUAL_DONE'`, `idx_tally_logs_shipment`, and `tally_settings.require_delivery_for_push INTEGER NOT NULL DEFAULT 1`.

- [ ] **Step 1: Write the failing migration test**

In `backend/database/migrations/tally_migration_test.go`, add `TestMigration0033_ManualDoneAndDeliveryGate` that:
1. Applies migrations `1..32` using `migrations.LoadEmbedded()` slice (`[:32]`) via `migrations.RunWithMigrations`, seeds `tally_settings` (`id=1`), a supplier + shipment, and inserts one `tally_voucher_logs` row for each of the 7 pre-existing statuses (`PUSHING`, `PUSHED`, `UNKNOWN`, `INCIDENT`, `FAILED`, `XML_EXPORTED`, `RESET`) using distinct `(shipment_id, entry_kind)` or non-active rows so all 7 exist before v33.
2. Runs `migrations.Run(ctx, db, "2.15.0", nil)` and asserts `res.CurrentVersion == 33` and `res.AppliedCount == 1`.
3. Asserts all 7 pre-existing rows survived intact, `tally_settings.require_delivery_for_push == 1`, both `idx_tally_active_push` and `idx_tally_logs_shipment` exist, inserting a `MANUAL_DONE` row succeeds, and inserting a `PUSHED` row (or second `MANUAL_DONE`) for the same `(shipment_id, entry_kind)` fails with a UNIQUE constraint error.
Also update `TestMigration0032_TallyPrimeIntegrationSchema` line 24 from `res.CurrentVersion != 32` to `res.CurrentVersion < 32`, and update exact `32` assertions to `33` in `runner_test.go`, `migrations_audit_test.go`, and `bootstrap_test.go`.

- [ ] **Step 2: Run migration test to verify it fails**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/database/migrations/... -run TestMigration0033`
Expected: FAIL (migration 0033 does not exist yet / version stays 32).

- [ ] **Step 3: Create `backend/database/migrations/sql/0033_tally_manual_done_and_delivery_gate.sql`**

Rebuild `tally_voucher_logs` as `tally_voucher_logs_new` with `'MANUAL_DONE'` added to `status CHECK(...)`, copy all 29 columns with an explicit `INSERT INTO tally_voucher_logs_new (...) SELECT ... FROM tally_voucher_logs`, `DROP TABLE tally_voucher_logs`, `ALTER TABLE tally_voucher_logs_new RENAME TO tally_voucher_logs`, recreate `idx_tally_active_push` (`WHERE status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','MANUAL_DONE')`) and `idx_tally_logs_shipment`, and run `ALTER TABLE tally_settings ADD COLUMN require_delivery_for_push INTEGER NOT NULL DEFAULT 1;`.

- [ ] **Step 4: Run migration and bootstrap tests to verify they pass**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/database/migrations/... ./backend/app/bootstrap/...`
Expected: PASS across all tests in `migrations` and `bootstrap`.

- [ ] **Step 5: Commit**

```bash
git add backend/database/migrations/sql/0033_tally_manual_done_and_delivery_gate.sql backend/database/migrations/tally_migration_test.go backend/database/migrations/runner_test.go backend/database/migrations/migrations_audit_test.go backend/app/bootstrap/bootstrap_test.go
git commit -m "feat(tally): add migration 0033 for MANUAL_DONE status and delivery gate"
```

---

### Task 2: Backend Models, Delivery-Done Rule, Settings Persistence & Safety Check 1 Gate

**Files:**
- Modify: `backend/models/tally.go`
- Modify: `backend/services/tally/mapper.go:55-78`
- Modify: `backend/services/tally/safety.go:25-107`
- Modify: `backend/services/tally/service.go` (`SaveSettings`, `loadTallySettings`, `PreviewShipmentVouchers`, `ListEligibleShipments`)
- Modify: `backend/services/tally/mapper_test.go`
- Modify: `backend/services/tally/service_test.go`

**Interfaces:**
- Produces:
  - `models.TallySettings.RequireDeliveryForPush bool` (`json:"requireDeliveryForPush"`)
  - `models.TallySettingsInput.RequireDeliveryForPush bool` (`json:"requireDeliveryForPush"`)
  - `models.TallyPushQueueRow.DeliveryDone bool` (`json:"deliveryDone"`) and `ShipmentStatus string` (`json:"shipmentStatus"`)
  - `models.TallyManualDoneRequest { ShipmentID, EntryKind, TallyVoucherNumber, VoucherDate, Note string }`
  - `models.TallyManualDoneResult { ShipmentID string; Invoice *TallyVoucherLog; BOE *TallyVoucherLog; Skipped []string; Message string }`
  - `tally.IsShipmentDeliveryDone(status, factoryDeliveryDate, dateOfDelivery string) bool`
  - `tally.EvaluateEligibilityWithDelivery(ctx models.BOECalculationContext, boe *models.BOEDetail, requireDelivery bool) (bool, string)`

- [ ] **Step 1: Write failing unit & service tests**

1. In `backend/services/tally/mapper_test.go`:
   - Add `TestIsShipmentDeliveryDone` table test covering every status (`docs-rcvd`, `in-transit`, `customs-clearance`, `ready-dly`, `in-warehouse`, `partially-delivered`, `delivered`, `cancelled`, `finalized`, `closed`, `completed`, mixed case) with empty dates vs populated `FactoryDeliveryDate` / `DateOfDelivery` (confirming `finalized`/`closed`/`completed`/`delivered` -> `true` even with empty dates; `partially-delivered`/`in-warehouse`/`cancelled` -> `false` even with dates; other statuses -> `true` iff either date is non-empty).
   - Add `TestEvaluateEligibilityWithDelivery` verifying `EvaluateEligibilityWithDelivery(ctx, boe, true)` returns `(false, "Awaiting Delivery")` when BOE is reconciled but undelivered, `(true, "Ready")` once delivered, and `(false, "Discrepancy Found")` when BOE has discrepancy even if undelivered (existing BOE checks run first). Keep `TestEvaluateEligibility` unchanged.
2. In `backend/services/tally/service_test.go`:
   - Add `TestDeliveryGate_BlocksPushAndXMLExportWhenRequireDeliveryEnabled` verifying:
     - Default `GetSettings().RequireDeliveryForPush == true`.
     - Reconciled shipment with `status = 'docs-rcvd'` and empty delivery dates has `Eligible == false`, `EligibilityBadge == "Awaiting Delivery"`, `DeliveryDone == false` in `ListEligibleShipments` and `PreviewShipmentVouchers`.
     - Both `PushVoucher` (returns `BLOCKED` / safety Check 1 failure mentioning `"Awaiting Delivery"`) and `ExportVoucherXML` (returns error mentioning `"Awaiting Delivery"`) are blocked while undelivered.
     - Updating `SaveSettings` with `RequireDeliveryForPush: false` persists `0` in DB (`GetSettings().RequireDeliveryForPush == false`) and immediately makes the shipment `Ready` and allows `ExportVoucherXML` / `PushVoucher`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/tally/... -run "TestIsShipmentDeliveryDone|TestEvaluateEligibilityWithDelivery|TestDeliveryGate"`
Expected: FAIL (new functions and fields undefined).

- [ ] **Step 3: Implement models, `IsShipmentDeliveryDone`, `EvaluateEligibilityWithDelivery`, settings persistence, and Check 1 delivery gate**

1. Update `backend/models/tally.go` with `RequireDeliveryForPush`, `DeliveryDone`, `ShipmentStatus`, `TallyManualDoneRequest`, and `TallyManualDoneResult`.
2. In `backend/services/tally/mapper.go`, implement `IsShipmentDeliveryDone` and `EvaluateEligibilityWithDelivery(ctx, boe, requireDelivery)`; delegate `EvaluateEligibility(ctx, boe)` to `EvaluateEligibilityWithDelivery(ctx, boe, false)`.
3. In `backend/services/tally/service.go`:
   - Update `loadTallySettings` and `SaveSettings` to read/write `require_delivery_for_push` (fallback struct sets `RequireDeliveryForPush: true`).
   - Update `ListEligibleShipments` SQL `SELECT` to select `COALESCE(s.status, 'docs-rcvd')`, `COALESCE(s.factory_delivery_date, '')`, `COALESCE(s.date_of_delivery, '')`, populate `sr.sh.Status`, `sr.sh.FactoryDeliveryDate`, `sr.sh.DateOfDelivery`, compute `deliveryDone := IsShipmentDeliveryDone(...)`, pass `settings.RequireDeliveryForPush` to `EvaluateEligibilityWithDelivery`, and set `row.DeliveryDone` / `row.ShipmentStatus`. (Load `settings` once in `ListEligibleShipments`.)
   - Update `PreviewShipmentVouchers` to pass `settings.RequireDeliveryForPush` to `EvaluateEligibilityWithDelivery`.
4. In `backend/services/tally/safety.go`:
   - Pass `settings.RequireDeliveryForPush` into `CheckLocalLockAndEligibility` (or add `requireDelivery bool` parameter) and update callers in `service.go` (`evaluateSafetyFromInputs`).

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/tally/...`
Expected: PASS (note: update `configureDefaultSettingsAndMappings` in `service_test.go` to pass `RequireDeliveryForPush: true`, since its fixture already has `FactoryDeliveryDate: "2026-12-16"`).

- [ ] **Step 5: Commit**

```bash
git add backend/models/tally.go backend/services/tally/mapper.go backend/services/tally/safety.go backend/services/tally/service.go backend/services/tally/mapper_test.go backend/services/tally/service_test.go
git commit -m "feat(tally): add delivery-done readiness and Check 1 push/XML gate"
```

---

### Task 3: Backend `MarkManualEntryDone`, `UndoManualEntryDone`, Lock Unification & `ControlService`

**Files:**
- Modify: `backend/services/tally/safety.go`
- Modify: `backend/services/tally/service.go`
- Modify: `backend/services/tally/control_service.go`
- Modify: `readonly_guard_test.go:85-100,255-268`
- Modify: `backend/services/tally/service_test.go`

**Interfaces:**
- Consumes: Task 1 schema (`MANUAL_DONE`), Task 2 models (`TallyManualDoneRequest`, `TallyManualDoneResult`) & `IsShipmentDeliveryDone`.
- Produces:
  - `(s *Service) MarkManualEntryDone(req models.TallyManualDoneRequest) (models.TallyManualDoneResult, error)`
  - `(s *Service) UndoManualEntryDone(logID, reason string) error`
  - `(c *ControlService) MarkManualEntryDone(req models.TallyManualDoneRequest) (models.TallyManualDoneResult, error)`
  - `(c *ControlService) UndoManualEntryDone(logID, reason string) error`

- [ ] **Step 1: Write failing backend tests**

In `backend/services/tally/service_test.go`:
1. `TestMarkManualEntryDone_SingleBothAndPartialSkip`:
   - Marking `INVOICE` alone creates a `MANUAL_DONE` row with `MANUAL-` remote_id prefix, optional `TallyVoucherNumber`, `VoucherDate`, `Narration`, `source_hash` populated, and an `audit_logs` row (`MARK_MANUAL_DONE`).
   - Calling `MarkManualEntryDone` with `EntryKind: "BOTH"` when `INVOICE` is already `PUSHED` (or `MANUAL_DONE`) skips `INVOICE` (`Skipped: ["INVOICE"]`) and marks `BOE` (`MANUAL_DONE`).
   - Calling `MarkManualEntryDone` with `EntryKind: "BOTH"` when `INVOICE` is free and `BOE` is `UNKNOWN` (or `PUSHING` / `INCIDENT`) fails the entire call and writes zero `MANUAL_DONE` rows or audit rows.
2. `TestMarkManualEntryDone_UnreconciledUndeliveredAndXMLExported`:
   - Works on an undelivered, unlinked, unreconciled shipment (no BOE, no `boe_calculations`, empty `VoucherDate`, empty `TallyVoucherNumber`), storing `source_hash = ""` without error, and that shipment appears in `ListEligibleShipments("")` with `InvoiceStatus == "MANUAL_DONE"`.
   - When an `XML_EXPORTED` row exists for the same `(shipment_id, entry_kind)`, `MarkManualEntryDone` succeeds, preserves the `XML_EXPORTED` row, and `ListEligibleShipments` reports `MANUAL_DONE` (ranked ahead of `XML_EXPORTED`).
3. `TestManualDone_LocksPushXMLVerifyAndUnlocksOnUndo`:
   - `ExportVoucherXML` and `PushVoucher` are blocked by safety Check 1 with message containing `"marked done manually"` and `"Undo Manual Done"`.
   - `VerifyPushStatus(manualLogID)` rejects with `"manual entries are not verified against Tally"`.
   - `UndoManualEntryDone(manualLogID, "   ")` rejects blank reason; `UndoManualEntryDone(pushedLogID, "reason")` rejects non-`MANUAL_DONE` row.
   - `UndoManualEntryDone(manualLogID, "Entered wrong invoice")` transitions status to `RESET` without Tally connectivity, writes `UNDO_MANUAL_DONE` audit log, and re-enables `ExportVoucherXML` / `PushVoucher`.
4. `TestManualDone_DriftDetectionAfterSourceChange`:
   - Mark `BOE` as `MANUAL_DONE` on a reconciled shipment, mutate `boe_calculations` IGST/CustomsDutyTotal, and verify `ListEligibleShipments` flags `ChangedAfterPush == true` and `BOEChangedAfterPush == true` with non-empty `DriftDiffs`.
5. In `readonly_guard_test.go`, add `MarkManualEntryDone` and `UndoManualEntryDone` to `tallyReadOnlyBlockedMethods` and `blockedCases`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/tally/... -run "TestMarkManualEntryDone|TestManualDone"`
Expected: FAIL (methods not defined).

- [ ] **Step 3: Implement `activeLockStatuses` helper, `MarkManualEntryDone`, `UndoManualEntryDone`, and `ControlService` wiring**

1. Define `activeLockStatuses = []string{"PUSHING", "PUSHED", "UNKNOWN", "INCIDENT", "MANUAL_DONE"}` (and `activeLockStatusSQL = "'PUSHING', 'PUSHED', 'UNKNOWN', 'INCIDENT', 'MANUAL_DONE'"`) in `backend/services/tally/service.go` and update all 5 places from Spec §5.3:
   - `ListEligibleShipments` `EXISTS (... tvl.status IN ('PUSHING', 'PUSHED', 'UNKNOWN', 'INCIDENT', 'MANUAL_DONE', 'XML_EXPORTED'))`
   - `batchLoadRankedTallyLogs` `orderExpr` (`MANUAL_DONE` in rank 0) & `baselineOnly` `status IN ('PUSHED', 'XML_EXPORTED', 'MANUAL_DONE')`
   - `checkConflictingActivePushLock`
   - `CheckLocalLockAndEligibility` in `safety.go` (add `case "MANUAL_DONE":` block message `"%s was marked done manually (Voucher #%s, log %s) — Undo Manual Done to push"` or without `#` when `activeVchNo == ""`)
   - `VerifyPushStatus`: add `case "MANUAL_DONE": return models.TallyVerifyResult{}, fmt.Errorf("cannot verify log %q: manual entries are not verified against Tally", logRow.ID)`.
2. Implement `MarkManualEntryDone(req models.TallyManualDoneRequest)` in `service.go`:
   - Lock `s.mu`, check `s.switching`, `s.requirePerm(security.PermTallyPush)`, `s.db`.
   - Validate `EntryKind` (`INVOICE`, `BOE`, `BOTH`) and load shipment/context best-effort (fail only if shipment doesn't exist or DB error).
   - Inside `transactions.WithinTx`: query existing active log per requested kind (`PUSHING`, `PUSHED`, `UNKNOWN`, `INCIDENT`, `MANUAL_DONE`):
     - If `PUSHED` or `MANUAL_DONE`: when `BOTH`, add to `Skipped`; when single kind, return clear error (`already pushed` / `already marked done manually`).
     - If `PUSHING`, `UNKNOWN`, or `INCIDENT`: return error immediately (aborts transaction; nothing saved).
     - Build row values per Spec §5.3 table (best-effort preview if `boe != nil`, else fallback settings/invoice/BE defaults; `remote_id = "MANUAL-" + uuid.NewString()`; `voucher_date` = normalized operator date if non-empty, else preview date if non-empty, else `""`; `source_hash` & `source_snapshot_json` from `computeCurrentSourceInputsBestEffort`; `narration` = trimmed note).
     - Insert row and call `s.audit.RecordTableAuditTx(tx, "tally_voucher_logs", logID, "INSERT", sess.UserID, nil, row, map[string]any{"action": "MARK_MANUAL_DONE"})`.
3. Implement `UndoManualEntryDone(logID, reason string)` in `service.go`:
   - Require `PermTallyPush`, non-empty `reason`, load log, require `logRow.Status == "MANUAL_DONE"`, update to `'RESET'` with `reset_reason`, `reset_by`, `reset_at` inside `transactions.WithinTx`, and record `UNDO_MANUAL_DONE` audit log. No Tally HTTP client needed.
4. Expose `MarkManualEntryDone` and `UndoManualEntryDone` on `ControlService` in `backend/services/tally/control_service.go`, and add both to `tallyReadOnlyBlockedMethods` and `blockedCases` in `readonly_guard_test.go`.

- [ ] **Step 4: Run Go tests to verify they pass**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/tally/...` and `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" -run TestReadOnlyGuard .`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/services/tally/safety.go backend/services/tally/service.go backend/services/tally/control_service.go backend/services/tally/service_test.go readonly_guard_test.go
git commit -m "feat(tally): implement MarkManualEntryDone, UndoManualEntryDone, and active locks"
```

---

### Task 4: Regenerate Wails Bindings & Update `tally-service.ts`

**Files:**
- Modify: `frontend/bindings/...` (generated via `wails3 generate bindings`)
- Modify: `frontend/src/services/tally-service.ts`

**Interfaces:**
- Consumes: Task 2 & Task 3 Go models and `ControlService` RPC methods.
- Produces:
  - Re-exported `TallyManualDoneRequest`, `TallyManualDoneResult` in `frontend/src/services/tally-service.ts`
  - `tallyService.markManualEntryDone(req: TallyManualDoneRequest): Promise<TallyManualDoneResult>`
  - `tallyService.undoManualEntryDone(logId: string, reason: string): Promise<void>`

- [ ] **Step 1: Regenerate Wails bindings**

Run: `wails3 generate bindings -f '-tags json1,sqlite_fts5,sqlite_foreign_keys' -clean=true -ts ./...`
Verify `frontend/bindings/github.com/janayuv/import-manager-next/backend/models/models.ts` includes `requireDeliveryForPush`, `deliveryDone`, `shipmentStatus`, `TallyManualDoneRequest`, `TallyManualDoneResult`, and `controlservice.js` includes `MarkManualEntryDone` and `UndoManualEntryDone`.

- [ ] **Step 2: Update `frontend/src/services/tally-service.ts`**

Import and re-export `TallyManualDoneRequest` and `TallyManualDoneResult`, and add `markManualEntryDone(req)` and `undoManualEntryDone(logId, reason)` to `tallyService`.

- [ ] **Step 3: Check TypeScript compilation**

Run: `cd frontend && npx tsc --noEmit`
Expected: May report missing `requireDeliveryForPush` / `deliveryDone` / `shipmentStatus` in existing test fixtures (`TallyMapping.test.tsx`, `TallyPush.test.tsx`) or `TallyMappingPage.tsx` — note and address in Tasks 5 & 6 (or update `DEFAULT_SETTINGS_INPUT` in Task 5 first if keeping commits green; wait — updating `TallyMappingPage.tsx` & `TallyMapping.test.tsx` in Task 5 and `TallyPush.test.tsx` in Task 6, or updating fixture defaults right after Task 4 if needed for green `tsc` before committing Task 4). Keep `tsc --noEmit` clean by updating fixture defaults in `TallyMappingPage.tsx` / `TallyMapping.test.tsx` / `TallyPush.test.tsx` if required, or verify bindings + service file compile cleanly.

- [ ] **Step 4: Commit**

```bash
git add frontend/bindings frontend/src/services/tally-service.ts
git commit -m "chore(tally): regenerate Wails bindings and extend tallyService"
```

---

### Task 5: Frontend `TallyMappingPage` Delivery Setting & `TallyAuditLogTab` `MANUAL_DONE` Support

**Files:**
- Modify: `frontend/src/pages/TallyMappingPage.tsx`
- Modify: `frontend/src/components/tally/TallyAuditLogTab.tsx`
- Modify: `frontend/src/pages/TallyMapping.test.tsx`

**Interfaces:**
- Consumes: Task 4 `TallySettings.requireDeliveryForPush`, `tallyService.undoManualEntryDone`.
- Produces: **Require delivery done before Ready / Push** switch in Tally Settings; `MANUAL_DONE` badge, status filter, and **Undo Manual** action in `TallyAuditLogTab`.

- [ ] **Step 1: Write failing tests in `frontend/src/pages/TallyMapping.test.tsx`**

1. Update `baseSettings` fixture with `requireDeliveryForPush: true`.
2. Add test verifying the **Require delivery done before Ready / Push** switch renders, reflects `settings.requireDeliveryForPush`, and passes the toggled boolean (`false` / `true`) to `tallyService.saveSettings`.
3. Add test in the Audit Log tab suite verifying a `MANUAL_DONE` log renders with the `MANUAL_DONE` badge, appears under the `MANUAL_DONE` status filter, does NOT show `Verify in Tally` or `Reset Push Lock`, and shows an `Undo Manual` button that prompts for a reason and calls `tallyService.undoManualEntryDone(log.id, reason)`.

- [ ] **Step 2: Run `TallyMapping.test.tsx` to verify failure**

Run: `cd frontend && npx vitest run src/pages/TallyMapping.test.tsx`
Expected: FAIL.

- [ ] **Step 3: Implement `TallyMappingPage.tsx` & `TallyAuditLogTab.tsx` changes**

1. In `TallyMappingPage.tsx`: add `requireDeliveryForPush: true` to `DEFAULT_SETTINGS_INPUT` and `settingsToInput`, and add a labeled `Switch` for **Require delivery done before Ready / Push** (`id="tally-require-delivery"`) in the Settings card.
2. In `TallyAuditLogTab.tsx`: add `MANUAL_DONE: 'info'` (or `'success'`) to `LOG_STATUS_VARIANTS` and `'MANUAL_DONE'` to `ALL_STATUSES`; when `log.status === 'MANUAL_DONE'`, hide `Verify` and `Reset Push Lock` and show an **Undo Manual** button with a reason dialog calling `tallyService.undoManualEntryDone(log.id, reason)`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd frontend && npx vitest run src/pages/TallyMapping.test.tsx`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add frontend/src/pages/TallyMappingPage.tsx frontend/src/components/tally/TallyAuditLogTab.tsx frontend/src/pages/TallyMapping.test.tsx
git commit -m "feat(tally): add delivery setting toggle and MANUAL_DONE audit log actions"
```

---

### Task 6: Frontend `TallyVoucherPreviewDialog`, `TallyPushPage` Queue Toggles, Quick Mark Done & Entry Finished Table

**Files:**
- Modify: `frontend/src/components/tally/TallyVoucherPreviewDialog.tsx`
- Modify: `frontend/src/pages/TallyPushPage.tsx`
- Modify: `frontend/src/pages/TallyPush.test.tsx`

**Interfaces:**
- Consumes: Task 4 `tallyService.markManualEntryDone`, `tallyService.undoManualEntryDone`, `TallyPushQueueRow.deliveryDone`, `TallyPushQueueRow.shipmentStatus`.
- Produces: Complete Manual Done / Undo UI in preview dialog and queue, **Delivered only** & **Hide finished** toggles, and paginated **Entry Finished Shipments** table.

- [ ] **Step 1: Write failing tests in `frontend/src/pages/TallyPush.test.tsx`**

Update `queueFixtures` and `baseSettings` with `deliveryDone`, `shipmentStatus`, and `requireDeliveryForPush: true`, then add tests covering:
1. **Delivered only toggle (default ON):** undelivered rows (`deliveryDone: false`, no active log or only `RESET`/`FAILED`) are hidden from **Shipment Voucher Queue** by default, while an undelivered row with `MANUAL_DONE`/`PUSHED`/`XML_EXPORTED`/`UNKNOWN`/`INCIDENT` remains visible; turning **Delivered only** OFF reveals all rows (including `Awaiting Delivery` badge), and toggling resets pagination to page 1.
2. **Hide finished toggle (default ON) & Entry Finished Shipments table:** rows where both `invoiceStatus` and `boeStatus` are in `['PUSHED', 'MANUAL_DONE']` move out of **Shipment Voucher Queue** into **Entry Finished Shipments** (with `Pushed` / `Manual Done` badges, `Changed after entry` badge if `changedAfterPush`, and its own pagination); turning **Hide finished** OFF returns them to the main queue and resets pagination. During `Hide finished` ON, the `PUSHED` status filter option is disabled/annotated.
3. **Quick Mark Done & Undo Manual in queue + finished table:** clicking **Mark Done** (`Invoice Done` / `BOE Done` / `Both Done`) opens the lightweight dialog (optional Voucher No., Voucher Date, Note), calls `tallyService.markManualEntryDone`, and reloads; clicking **Undo Manual** on a `MANUAL_DONE` entry in **Entry Finished Shipments** (or queue) requires a non-empty reason and calls `tallyService.undoManualEntryDone`.
4. **Preview Dialog `MANUAL_DONE` & `Awaiting Delivery`:** `MANUAL_DONE` shows `Manual Done` badge, disables `Download Tally XML` / `Confirm & Push to Tally` / `Push Both`, hides `Verify in Tally` / `Reset Push Lock`, and shows `Undo Manual Done`; unlocked tabs show `Mark as Done Manually`; ineligible `Awaiting Delivery` banner explains delivery completion requirement.

- [ ] **Step 2: Run `TallyPush.test.tsx` to verify failure**

Run: `cd frontend && npx vitest run src/pages/TallyPush.test.tsx`
Expected: FAIL.

- [ ] **Step 3: Implement `TallyVoucherPreviewDialog.tsx` and `TallyPushPage.tsx`**

1. In `TallyVoucherPreviewDialog.tsx`:
   - Add `'MANUAL_DONE'` to `LOCKED_LOG_STATUSES` and to `findRelevantLog` rank order (at rank 3 alongside `PUSHED`).
   - Render `Manual Done` badge variant (`info` or `success`) in tab log bar.
   - Show **Mark as Done Manually** button when `!kindLog || !LOCKED_LOG_STATUSES.has(kindLog.status)` (opens inline form for optional Voucher No., Voucher Date, Note -> `tallyService.markManualEntryDone`); show **Undo Manual Done** button when `kindLog?.status === 'MANUAL_DONE'` (opens inline reason form -> `tallyService.undoManualEntryDone`).
   - Update ineligible banner description for `Awaiting Delivery` to explain delivery must be completed (or toggle off the delivery requirement in Tally Settings).
2. In `TallyPushPage.tsx`:
   - Handle `'MANUAL_DONE'` in `getEntryStatusMeta` (`Manual Done (Vch #...)` / `Manual Done`), `rowNeedsAttention`, and status filter (`FINISHED` or existing filters).
   - Add `deliveredOnly` (default `true`) and `hideFinished` (default `true`) switches in the queue toolbar; reset `currentPage` to `1` when either changes; disable `PUSHED` filter option while `hideFinished` is ON (auto-reset `statusFilter` to `'ALL'` if `'PUSHED'` was active when `hideFinished` turns ON).
   - Implement `isRowFinished(row)` (`['PUSHED', 'MANUAL_DONE'].includes(row.invoiceStatus) && ['PUSHED', 'MANUAL_DONE'].includes(row.boeStatus)`) and `hasActiveOrPendingLog(row)` (either `invoiceStatus` or `boeStatus` is non-empty and not in `['RESET', 'FAILED']`).
   - Filter active queue by `deliveredOnly` (`row.deliveryDone || hasActiveOrPendingLog(row)`), `hideFinished` (`!isRowFinished(row)`), `search`, and `statusFilter`, computing KPI metrics on the active visible queue set (plus finished count on the **Entry Finished Shipments** card).
   - Add quick **Mark Done** action menu (`Invoice Done`, `BOE Done`, `Both Done`) + modal dialog on queue rows.
   - Render **Entry Finished Shipments** card/table below **Shipment Voucher Queue** with search/status respect (or dedicated search/pagination `finishedPage` / `finishedPageSize`), showing completion badges (`Pushed` / `Manual Done`), `Changed after entry` drift button, **Undo Manual** (opens reason dialog for `invoiceLogId`/`boeLogId` when `MANUAL_DONE`), and **Preview** button.

- [ ] **Step 4: Run `TallyPush.test.tsx` to verify it passes**

Run: `cd frontend && npx vitest run src/pages/TallyPush.test.tsx`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add frontend/src/components/tally/TallyVoucherPreviewDialog.tsx frontend/src/pages/TallyPushPage.tsx frontend/src/pages/TallyPush.test.tsx
git commit -m "feat(tally): add manual done actions, delivery/finished toggles, and finished shipments table"
```

---

### Task 7: End-to-End Verification

**Files:**
- Verify only (no planned code edits unless a check surfaces an issue).

- [ ] **Step 1: Run full Go verification**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/tally/... ./backend/database/migrations/... ./backend/app/bootstrap/...`
Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" -run TestReadOnlyGuard .`
Expected: All PASS.

- [ ] **Step 2: Run full frontend typecheck, tests, and production build**

Run: `cd frontend && npx tsc --noEmit && npx vitest run && npm run build`
Expected: Zero TypeScript errors, all Vitest files PASS, Vite build succeeds.

---

## Self-Review Checklist
1. **Spec coverage:**
   - §5.1 Migration `0033` (CHECK, both indexes, `require_delivery_for_push` default 1) → Task 1.
   - §5.2 `IsShipmentDeliveryDone` helper (all statuses + fallback dates) → Task 2.
   - §5.3 Settings, `EvaluateEligibilityWithDelivery`, `CheckLocalLockAndEligibility`, `ListEligibleShipments`, `activeLockStatuses`, `VerifyPushStatus`, `MarkManualEntryDone`, `UndoManualEntryDone`, `ControlService` → Tasks 2 & 3.
   - §3 Read-only guard + bindings → Tasks 3 & 4.
   - §5.4 `TallyMappingPage`, `TallyAuditLogTab`, `TallyVoucherPreviewDialog`, `TallyPushPage` → Tasks 5 & 6.
   - §6 Verification plan → Tasks 1–3, 5–7.
2. **Type & name consistency:** `MarkManualEntryDone`, `UndoManualEntryDone`, `TallyManualDoneRequest`, `TallyManualDoneResult`, `RequireDeliveryForPush` / `requireDeliveryForPush`, `DeliveryDone` / `deliveryDone`, `ShipmentStatus` / `shipmentStatus`, `IsShipmentDeliveryDone`, `EvaluateEligibilityWithDelivery` match across all tasks.
3. **Review Focus pinned to tests:** All 5 Review Focus items have explicit test assertions in Tasks 2, 3, 5, and 6.
