# Design: Manual Voucher Done, Delivery-Ready Gating & Entry Finished Table

**Date:** 2026-12-17  
**Status:** Proposed — Revision 2 (review findings folded in, awaiting approval)

## 1. Intent & Why
Operators sometimes enter the **Invoice Entry** and/or **BOE Entry** manually in Tally Prime outside Import Manager. Currently those shipments remain unmarked and stay mixed into **Shipment Voucher Queue**, and shipments whose delivery is not yet completed also appear as ready in the queue. This change lets operators mark manual entries as done, hides completed shipments from the active queue into a dedicated **Entry Finished Shipments** table, and gates queue readiness, preview push and XML export on delivery completion.

## 2. Goals, Non-Goals & Anti-Goals
- **Goals:**
  - Mark `INVOICE`, `BOE`, or `BOTH` entries as manually done (`MANUAL_DONE`) with optional Tally voucher number, optional Tally voucher date and note, plus an **Undo Manual Done** action (`RESET`, reason required).
  - Lock `MANUAL_DONE` entries against accidental XML export or live Tally push everywhere the code checks for an active lock (see §5.3), not only in `CheckLocalLockAndEligibility`.
  - Add a **Require delivery done before Ready / Push** option (`require_delivery_for_push`, enabled by default). When ON, an undelivered shipment is ineligible: queue badge `Awaiting Delivery`, Push and XML Export blocked by safety Check 1. Plus a **Delivered only** queue toggle (ON by default) so **Shipment Voucher Queue** shows only delivered shipments.
  - Add a **Hide finished from queue** toggle (ON by default) on **Shipment Voucher Queue**, and display shipments where **both** Invoice and BOE are completed (`PUSHED` or `MANUAL_DONE`) in a separate **Entry Finished Shipments** table.
  - Detect source-data drift after a manual entry, the same way drift is detected after a push.
- **Non-Goals:**
  - Querying Tally Prime to verify manually entered vouchers (manual entries are operator-attested and do not require live Tally connectivity to mark or undo).
  - Bulk-importing historical manual entries from Excel/CSV.
- **Anti-Goals:**
  - Allowing a `MANUAL_DONE` entry to be silently overwritten by `PushVoucher` / `PushBothVouchers` without an explicit undo.
  - Dropping in-flight/locked entries (`PUSHING`, `PUSHED`, `MANUAL_DONE`, `XML_EXPORTED`, `UNKNOWN`, `INCIDENT`) from view if delivery metadata is later edited.
  - Gating **Mark Done** on delivery or on eligibility: an operator may have entered the voucher in Tally before delivery or before the BOE calculation is reconciled.

## 3. Constraints
- SQLite `tally_voucher_logs` `CHECK` constraint and partial unique index `idx_tally_active_push` must be rebuilt via a new migration (`0033_tally_manual_done_and_delivery_gate.sql`) preserving all existing rows. The migration runner already disables foreign keys before the migration transaction, so a standard create-new / copy / drop / rename rebuild is safe.
- The rebuild must copy data with an explicit column list and recreate **both** indexes: `idx_tally_active_push` and `idx_tally_logs_shipment`.
- Read-only mode: `readonly_guard_dev.go` is an **allow-list**, so new mutating methods are blocked automatically and must **not** be added to `readOnlyAllowedMethods`. Add `MarkManualEntryDone` and `UndoManualEntryDone` to `tallyReadOnlyBlockedMethods` in `readonly_guard_test.go` (its exhaustive classification test fails until they are classified). `readonly_guard_prod.go` is a no-op and needs no change. Regenerate Wails TypeScript bindings.
- Existing `tally.push` RBAC permission governs `MarkManualEntryDone` and `UndoManualEntryDone`.

## 4. Approaches Considered
1. **Approach 1 (Selected): Unified `MANUAL_DONE` status in `tally_voucher_logs` + Delivery Setting & Queue Toggles**
   - Store `MANUAL_DONE` directly in `tally_voucher_logs` (included in `idx_tally_active_push`), add `require_delivery_for_push` to `tally_settings`, and split `TallyPushPage` into **Shipment Voucher Queue** and **Entry Finished Shipments** with **Delivered only** and **Hide finished** toggles.
   - *Trade-off:* Requires SQLite table rebuild in migration `0033`, but preserves a single source of truth, automatic duplicate-push locking, and unified audit logs.
2. **Approach 2 (Rejected): Separate manual-done columns on `shipments` + hard-filtering `ListEligibleShipments`**
   - *Trade-off:* Avoids rebuilding `tally_voucher_logs`, but fragments entry state across two tables and prevents operators from toggling undelivered/finished visibility when troubleshooting.

## 5. Architecture & Key Decisions

### 5.1 Database (`0033_tally_manual_done_and_delivery_gate.sql`)
- Rebuild `tally_voucher_logs` to allow `'MANUAL_DONE'` in `status CHECK(...)`.
- Recreate `idx_tally_active_push (shipment_id, entry_kind) WHERE status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','MANUAL_DONE')`.
- Recreate `idx_tally_logs_shipment (shipment_id, entry_kind, pushed_at)`.
- Add `require_delivery_for_push INTEGER NOT NULL DEFAULT 1` to `tally_settings`.

### 5.2 Delivery-done rule (one shared Go helper)
- Add `IsShipmentDeliveryDone(status, factoryDeliveryDate, dateOfDelivery string) bool` in the tally package (or a shared shipment helper) and use it in both the queue and the preview/safety paths. The frontend uses the server's `DeliveryDone` field and does not re-derive it in TypeScript.
- Rule (status compared case-insensitively):
  - `delivered`, `finalized`, `completed`, `closed` → `true`.
  - `partially-delivered`, `in-warehouse`, `cancelled` → `false`.
  - Any other status → `true` if `factory_delivery_date` or `date_of_delivery` is non-empty after trimming, else `false`.
- Note: migration `0012` defines "delivered" as `status = 'delivered' OR date_of_delivery set` (no factory date). This feature uses the helper above; aligning `0012`'s view is out of scope.

### 5.3 Backend (`backend/models/tally.go`, `backend/services/tally/`)
- **Models:** add `RequireDeliveryForPush bool` to `TallySettings` / `TallySettingsInput`; add `DeliveryDone bool` and `ShipmentStatus string` to `TallyPushQueueRow`; add `TallyManualDoneRequest { ShipmentID, EntryKind (INVOICE|BOE|BOTH), TallyVoucherNumber, VoucherDate, Note }`.
- **Settings persistence:** add the column to `loadTallySettings` and the `SaveSettings` column list.
- **Eligibility:** add `EvaluateEligibilityWithDelivery(ctx, boe, requireDelivery)`; `EvaluateEligibility(ctx, boe)` delegates with `false` so existing tests keep their meaning. When `requireDelivery` is true and the delivery helper returns false, return `(false, "Awaiting Delivery")` after the existing BOE checks. Callers that must pass `settings.RequireDeliveryForPush`:
  - `ListEligibleShipments` (queue badge),
  - `PreviewShipmentVouchers` (dialog eligibility),
  - `CheckLocalLockAndEligibility` (safety Check 1, so Push **and** XML Export are blocked while awaiting delivery).
- **Queue query fix:** `ListEligibleShipments` currently selects neither `s.status` nor the two delivery dates separately (they are merged in one `COALESCE`). Select `s.status`, `s.factory_delivery_date` and `s.date_of_delivery` as separate columns, populate `sh.Status` / dates before building the context, and keep `DeliveryDate` as the display value.
- **Single active-lock status list:** introduce `activeLockStatuses = PUSHING, PUSHED, UNKNOWN, INCIDENT, MANUAL_DONE` (plus a SQL placeholder helper) and use it everywhere the list is hard-coded today:

  | Location | Change |
  |---|---|
  | `ListEligibleShipments` `EXISTS (... tvl.status IN ...)` | Include `MANUAL_DONE` (keep `XML_EXPORTED`), so shipments with only manual entries and no BOE link still appear |
  | `batchLoadRankedTallyLogs` order expression | Rank `MANUAL_DONE` with the active statuses (0) |
  | `batchLoadRankedTallyLogs` baseline filter | Include `MANUAL_DONE` so drift is detected after manual entry |
  | `checkConflictingActivePushLock` | Include `MANUAL_DONE` |
  | `CheckLocalLockAndEligibility` query + `switch` | Include `MANUAL_DONE`; block message: `"<KIND> was marked done manually (Voucher #N, log X) — Undo Manual Done to push"` |
  | `VerifyPushStatus` | Explicitly reject `MANUAL_DONE` ("manual entries are not verified against Tally") |
  | `ResetPushLock` | Unchanged (PUSHED/INCIDENT only); `MANUAL_DONE` uses `UndoManualEntryDone` |

- **`MarkManualEntryDone(req TallyManualDoneRequest)`:**
  - Not gated on delivery or eligibility.
  - `BOTH` behaviour: kinds already `PUSHED` or `MANUAL_DONE` are skipped (returned as `skipped`); if either kind has `PUSHING`, `UNKNOWN` or `INCIDENT`, the whole call fails. All inserts and audit rows are written in **one transaction**.
  - Field values for the `NOT NULL` columns of the inserted row:

    | Column | Value |
    |---|---|
    | `voucher_type` | From preview if it builds, else the configured `invoice_voucher_type` / `boe_voucher_type` |
    | `voucher_date` | Operator-entered date if given, else preview date, else `''` |
    | `total_amount_inr` | Preview total if it builds, else `0` |
    | `primary_ref_no`, `boe_ref_no`, `ref_type` | From preview if it builds, else invoice number / BE number / `''` |
    | `narration` | Operator note (may be `''`) |
    | `remote_id` | `MANUAL-<uuid>` (never matches a Tally REMOTEID lookup) |
    | `request_xml`, `response_xml` | `''` |
    | `source_hash`, `source_snapshot_json` | From current source inputs when computable, else `''` (no drift tracking) |
    | `tally_voucher_number` | Operator-entered, optional |
    | `pushed_by`, `pushed_at` | Session user, now (UTC RFC3339) |
  - Writes `audit_logs` via `RecordTableAuditTx` with action `MARK_MANUAL_DONE`.
  - If an `XML_EXPORTED` log exists for the kind it is left as is; the `MANUAL_DONE` lock prevents Check 5 adoption until undone.
- **`UndoManualEntryDone(logID, reason)`:** reason required (non-blank); only `MANUAL_DONE` → `RESET` (sets `reset_reason`, `reset_by`, `reset_at`); no live Tally connection; writes `audit_logs` with action `UNDO_MANUAL_DONE`.
- **`ControlService`:** expose both methods.

### 5.4 Frontend (`TallyPushPage.tsx`, `TallyVoucherPreviewDialog.tsx`, `TallyMappingPage.tsx`, `TallyAuditLogTab.tsx`, `tally-service.ts`)
- **`TallyPushPage`:**
  - **Delivered only** toggle (default ON): shows rows where `deliveryDone` is true **or** the row has any Invoice/BOE log other than `RESET`/`FAILED` (anti-goal: locked/in-flight rows always stay visible).
  - **Hide finished** toggle (default ON): moves rows where both `invoiceStatus` and `boeStatus` are `PUSHED` or `MANUAL_DONE` out of the queue into **Entry Finished Shipments**.
  - Queue rows: quick **Mark Done** actions (`Invoice Done`, `BOE Done`, `Both Done`, with optional voucher no./date/note dialog) + `Preview & Push`.
  - **Entry Finished Shipments** card/table: completion badges per kind (`Pushed` / `Manual Done`), a **Changed after entry** badge when `changedAfterPush` is true, **Undo Manual** (reason prompt) and **Preview** actions; its own pagination.
  - Filters apply before pagination; changing either toggle resets `currentPage` (add both to the existing reset effect).
  - The existing `PUSHED` status-filter option is disabled (or relabelled) while **Hide finished** is ON; metrics are computed on the visible queue set.
  - Status badge helper, `rowHasStatus` filters and `rowNeedsAttention` handle `MANUAL_DONE`.
- **`TallyVoucherPreviewDialog`:** add `MANUAL_DONE` to `LOCKED_LOG_STATUSES` and to the log priority order; render `Manual Done` badge; lock XML/Push while `MANUAL_DONE`; **Mark as Done Manually** (when unlocked) and **Undo Manual Done** (when `MANUAL_DONE`) buttons per tab; show `Awaiting Delivery` as the ineligible reason.
- **`TallyMappingPage`:** **Require delivery done before Ready / Push** switch in Tally Settings.
- **`TallyAuditLogTab`:** `MANUAL_DONE` badge colour and filter option; no Verify/Reset buttons for `MANUAL_DONE` rows (Undo instead).

## 6. Verification Plan
- **Go tests:**
  - Migration `0033`: schema accepts `MANUAL_DONE`; one seeded row of each of the 7 pre-existing statuses survives the rebuild unchanged; both indexes exist; the unique index rejects `MANUAL_DONE` and `PUSHED` for the same shipment/kind; `require_delivery_for_push` defaults to 1.
  - `MarkManualEntryDone`: `INVOICE`, `BOE`, `BOTH`; `BOTH` with one kind already `PUSHED` (skip) and with one kind `UNKNOWN` (whole call fails, nothing written); works for an undelivered and for an unreconciled shipment; `remote_id` prefix; audit row written.
  - Push/XML export blocked by `MANUAL_DONE` (Check 1 message), and allowed again after `UndoManualEntryDone`.
  - `UndoManualEntryDone`: blank reason rejected; non-`MANUAL_DONE` log rejected; `VerifyPushStatus` rejects `MANUAL_DONE`.
  - Delivery helper table test covering every status in `shipment_statuses` plus `partially-delivered` / `in-warehouse`, with and without dates (including `finalized`/`closed` with no date → delivered).
  - `ListEligibleShipments`: `DeliveryDone`/`ShipmentStatus` populated; `Awaiting Delivery` badge only when the setting is ON; shipment with only a `MANUAL_DONE` log and no BOE link appears; drift flagged after source change on a manual entry with a stored hash.
  - Existing `TestEvaluateEligibility` unchanged (delegates with `false`) plus new delivery-gate cases.
  - `readonly_guard_test.go`: both new methods classified as blocked.
- **Frontend tests** (`TallyPush.test.tsx`, `TallyMapping.test.tsx`): manual-done marking & undo; **Hide finished** moves rows to **Entry Finished Shipments**; **Delivered only** hides undelivered rows but keeps rows with locked logs visible; toggles reset pagination; settings switch saves; plus `tsc --noEmit` and `vitest run`.
