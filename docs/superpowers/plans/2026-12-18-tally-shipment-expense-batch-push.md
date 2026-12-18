# Tally Shipment-Wise Expense Invoice Selection, Preview & Direct Push Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a **By Shipment** view to `/tally-expenses` where an operator picks a shipment, sees every expense invoice linked to it, selects the eligible ones, previews/edits their `Expenses Journal` vouchers together, runs pre-flight checks, and pushes them to Tally Prime one invoice at a time (or exports their XMLs in Phase 1a).

**Architecture:** Frontend-only. Reuse the existing Go RPCs (`ListEligibleExpenseInvoices`, `PreviewExpenseVouchers`, `RunExpenseSafetyCheck`, `ExportExpenseVoucherXML`, `PushExpenseVoucher`, `PushBothExpenseVouchers`) unchanged, so the 5-check safety gates, `s.mu` serialization, `tally_expense_logs` state machine, source-hash drift guard, AUTO RefType re-resolution at push time, RBAC (`tally.push`) and `readonly_guard` classifications all stay as they are. Group `TallyExpenseQueueRow[]` by `shipmentId` in pure helpers, extract the voucher editor from the 1,870-line `TallyExpensePreviewDialog.tsx` into `TallyExpenseVoucherEditor.tsx`, and add `TallyShipmentExpensesPanel.tsx` + `TallyBatchExpensePreviewDialog.tsx` behind an `All Invoices` / `By Shipment` switch in `TallyExpensesPage.tsx`.

**Tech Stack:** React 19, TypeScript 5.8, Tailwind CSS v4, Radix UI (`Dialog`, `Tabs`, `Select`, `Switch`), existing `SearchableCombobox`, native `<input type="checkbox">` (as the page already uses), Lucide icons, Sonner toasts, Vitest 3, Testing Library.

**Spec:** No dedicated spec. This plan extends [2026-12-18-tally-expense-invoice-entry-design.md](../specs/2026-12-18-tally-expense-invoice-entry-design.md) (queue section, line ~282, and "group rows that share a CHA invoice … push the group in order", line ~367) and builds on [2026-12-18-tally-expense-invoice-entry.md](./2026-12-18-tally-expense-invoice-entry.md).

## Revision Notes (2026-12-18 review against code)

Changes from the first draft, each checked against `backend/services/tally/expense_service.go`, `expense_safety.go`, `TallyExpensePreviewDialog.tsx` and `TallyExpensesPage.tsx`:

1. **`XML_EXPORTED` is not a lock.** `activeLockStatusSQL` is `PUSHING, PUSHED, UNKNOWN, INCIDENT, MANUAL_DONE`. A live push of an `XML_EXPORTED` entry adopts the imported voucher by REMOTEID (Check 5) or creates it. The scope helpers now take a `mode` (`'LIVE' | 'XML'`): in LIVE mode `XML_EXPORTED` stays pushable; in XML mode it counts as already exported.
2. **A blocking status on either entry blocks the whole row.** `PUSHING`/`UNKNOWN`/`INCIDENT` on Bill *or* CHA → scope `NONE` (matches `isExpenseEntryBlockingBoth`). Also added: a CHA invoice whose CHA entry is finished but whose Bill is not gets `BILL_ONLY`.
3. **The batch stops on `UNKNOWN` and on thrown errors.** `UNKNOWN` means the Tally state is unclear (timeout/connection), and a thrown error means a company switch, a permission problem or no DB. Pushing more vouchers after either is unsafe. `FAILED`/`BLOCKED` continue with unrelated invoices only.
4. **Retry recomputes scope from fresh data.** After a `PARTIAL` result (Bill `PUSHED`, CHA failed), retrying as `BILL_AND_CHA` would make `PushBothExpenseVouchers` report Bill `BLOCKED` ("already pushed") and still push CHA. Retry re-fetches previews and retries as `CHA_ONLY`.
5. **CHA ref type for later group members is provisional.** The preview for `377A · 2 of 2` is loaded before `1 of 2` is pushed, so it shows `New Ref`. The backend re-resolves AUTO RefType at push time **only when no override is sent**, so the batch editor locks the CHA RefType selects for any member whose earlier member is in the same batch and still unpushed.
6. **Pushes and exports are strictly sequential.** Offline (XML) AUTO resolution for `2 of 2` reads the `XML_EXPORTED` log that `1 of 2`'s export just wrote (`queryLocalCHARefLogs`). Never use `Promise.all` for export or push.
7. **Push is gated and confirmed.** The single dialog needs a passing safety report before Push. The batch now needs one too (fresh `canPush` for every included invoice's checkable entry; any edit clears it), plus a confirmation step that names the Tally company, the voucher count and the total. The dialog cannot be closed while a run is in progress; **Stop after current** ends it cleanly.
8. **Duplicate manual voucher numbers inside the batch** are caught client-side (Check 5 only sees vouchers already in Tally).
9. **Batch date respects CHA ≥ Bill.** Check 2 blocks `CHAVoucherDate < BillVoucherDate`. For `CHA_ONLY` rows the Bill date is the persisted log date, so **Apply Date to All** skips (and flags) a CHA entry it would put before its Bill.
10. **Legacy rows are excluded from bulk selection.** These are rows from before go-live, most likely already entered by hand. They can still be ticked one by one, with a warning badge.
11. **By Shipment uses the full `rows` array.** It ignores the page's search, status, mode, `Hide finished` and `Show legacy` filters, so "show all invoices of the shipment" actually holds.
12. **Tests live in their own files** with shared fixtures. Task 3 tests now pass inside Task 3, so the draft's "wire temporary render or proceed" step is gone. `TallyExpenses.test.tsx` is already 1,718 lines.
13. **Reuse `SearchableCombobox`** for the shipment picker instead of a new Popover + Input list.
14. Dropped `readyCount`, which duplicated `actionableCount`. Every count now has a definition.

## Global Constraints

- **1:1 voucher scope:** each selected `expense_invoice` produces its own `EXPENSE_BILL` (and optional `EXPENSE_CHA_REIMB`) voucher. No clubbing of invoices into one Tally voucher.
- **No backend changes:** no edits under `backend/`, to `readonly_guard_*.go`, to Go RPC signatures or to the `tally_expense_logs` schema. Verify at the end with `git diff --stat -- backend readonly_guard_dev.go readonly_guard_prod.go`, which must print nothing.
- **Default view unchanged:** `All Invoices` stays the default on `/tally-expenses` unless `?shipmentId=` is present. Existing `?expenseInvoiceId=` handling keeps working, and when both are present, `expenseInvoiceId` wins (it opens the single preview).
- **Show every invoice of the shipment:** `By Shipment` reads the full `rows` from `loadQueue` and ignores the page's search/status/mode/`Hide finished`/`Show legacy` filters.
- **Selectable = scope ≠ `NONE`** for the current mode, and `eligible && !needsMapping`. Legacy rows are never picked by the header checkbox or **Select All Ready**.
- **Order:** selected items are always ordered by `groupExpenseRowsByCha` (`chaGroupIndex` ascending within a group).
- **CHA group rule:** if a group member ends `FAILED`/`BLOCKED`/`PARTIAL`/`UNKNOWN`/`SKIPPED`, every later member of the same `chaGroupKey` in this run is `SKIPPED` (live push and XML export alike).
- **Stop rule:** a result with status `UNKNOWN`, or any thrown error (`isWaitingForCompanySwitchError` included), stops the run. Remaining items become `NOT_RUN`.
- **Sequential I/O only** for safety checks, exports and pushes.
- **RBAC & phases:** Push needs `hasPermission('tally.push') && settings.livePushEnabled`. **Export Selected XMLs** needs `tally.push` and is offered when `!livePushEnabled` (Phase 1a). Without `tally.push` the view is read-only (selection disabled, Single Preview still works).
- **Copy:** CHA explanation note, verbatim: `CHA Reimbursement will be safety-checked and pushed automatically right after Expense Bill succeeds.` Provisional-ref note, verbatim: `Ref type for this CHA entry is resolved at push time, after the earlier invoice in this CHA group is pushed.`
- **Verification:** `cd frontend && npm run type-check && npm test`.

## Review Focus

1. **`UNKNOWN` mid-batch:** invoice 2 of 4 returns `UNKNOWN` → invoices 3–4 are not pushed and marked `NOT_RUN`, and the banner says to run Verify in Tally from Single Preview. *(test in Task 4)*
2. **Retry after a partial result:** Bill `PUSHED` + CHA `FAILED` → **Retry Failed** re-fetches previews and calls `pushExpenseVoucher` with `entryKind: 'EXPENSE_CHA_REIMB'` only, never `pushBothExpenseVouchers`. *(test in Task 4)*
3. **Stale selection after refresh:** after the batch closes and `onMutated()` reloads `rows`, rows that are now `PUSHED` drop out of the panel's selection and the voucher count updates. Switching shipments clears the selection. *(test in Task 3)*
4. **Duplicate manual voucher numbers inside one batch:** two included vouchers with voucher number `640` → Run Safety Checks and Push are disabled, with an inline error on both. *(test in Task 4)*
5. **Closing the dialog mid-run:** Escape or an outside click while pushing does not close the dialog. **Stop after current** finishes the in-flight call and stops. *(test in Task 4)*

---

### Task 1: Shipment Grouping & Batch Scope Helpers

**Files:**
- Modify: `frontend/src/components/tally/tally-expense-helpers.ts`
- Create: `frontend/src/pages/__fixtures__/tally-expense-fixtures.ts` (move `baseSettings`, `queueFixtures`, `makeExpensePreviewsFixture` out of `TallyExpenses.test.tsx` and import them back there unchanged)
- Create: `frontend/src/components/tally/tally-expense-helpers.test.ts`

**Interfaces:**
- Consumes: `TallyExpenseQueueRow`, `FINISHED_ENTRY_STATUSES`, `ACTIVE_BLOCKING_STATUSES` from `@/services/tally-service`; existing `groupExpenseRowsByCha`, `isExpenseRowFinished`.
- Produces:
  - `export type BatchRunMode = 'LIVE' | 'XML'`
  - `export type BatchPushScope = 'BILL_AND_CHA' | 'BILL_ONLY' | 'CHA_ONLY' | 'NONE'`
  - `export interface ShipmentExpenseGroup { shipmentId; shipmentInvoiceNo; shipmentInvoiceDate; shipmentMode; beNumber; beDate; supplierName; supplierShortName: string; rows: TallyExpenseQueueRow[]; totalNetPayableInr: number; actionableCount: number; finishedCount: number; blockedCount: number; needsMappingCount: number }`
    - `actionableCount` = rows where `isRowSelectableForBatch(row, 'LIVE')`; `finishedCount` = `isExpenseRowFinished`; `blockedCount` = rows with Bill or (CHA rows) CHA status in `ACTIVE_BLOCKING_STATUSES`; `needsMappingCount` = `row.needsMapping`.
  - `export function groupExpenseRowsByShipment(rows: TallyExpenseQueueRow[]): ShipmentExpenseGroup[]`: skips blank `shipmentId`; rows inside a group ordered by `groupExpenseRowsByCha`; groups sorted `actionableCount > 0` first, then `shipmentInvoiceDate` descending (ISO string compare), then `shipmentInvoiceNo` ascending.
  - `export function getAvailableBatchScopes(row: TallyExpenseQueueRow, mode: BatchRunMode): Exclude<BatchPushScope, 'NONE'>[]`
  - `export function getDefaultBatchScope(row: TallyExpenseQueueRow, mode: BatchRunMode): BatchPushScope`: first of available, else `'NONE'`
  - `export function isRowSelectableForBatch(row: TallyExpenseQueueRow, mode: BatchRunMode): boolean`
  - `export function isRowBulkSelectable(row: TallyExpenseQueueRow, mode: BatchRunMode): boolean`: selectable `&& !row.isLegacy`
  - `export function countBatchVouchers(items: { scope: BatchPushScope }[]): number`
  - `export function findUnselectedEarlierChaMembers(row: TallyExpenseQueueRow, shipmentRows: TallyExpenseQueueRow[], selectedIds: ReadonlySet<string>): TallyExpenseQueueRow[]`: same `chaGroupKey`, lower `chaGroupIndex`, CHA entry not finished, not in `selectedIds`

Scope rules (an entry is "open" when its status is `''`, `FAILED` or `RESET`, or `XML_EXPORTED` in LIVE mode; "done" when it is `PUSHED`/`MANUAL_DONE`, or `XML_EXPORTED` in XML mode):
- `!eligible || needsMapping` → `[]`
- Bill or (CHA row) CHA in `ACTIVE_BLOCKING_STATUSES` → `[]`
- Direct row: Bill open → `['BILL_ONLY']`
- CHA row: Bill open & CHA open → `['BILL_AND_CHA', 'BILL_ONLY']`; Bill done & CHA open → `['CHA_ONLY']`; Bill open & CHA done → `['BILL_ONLY']`
- Otherwise `[]`

- [ ] **Step 1: Move fixtures; confirm the baseline still passes**

Run: `cd frontend && npm test -- src/pages/TallyExpenses.test.tsx`
Expected: PASS, with the same test count as before the move.

- [ ] **Step 2: Write failing tests in `tally-expense-helpers.test.ts`** (fixture rows overridden per case)

- `groupExpenseRowsByShipment(queueFixtures)` → `SHP-102` group has rows `['EXP-CHA-1', 'EXP-CHA-2']` in that order. Groups with `actionableCount > 0` come before `SHP-105` (only `EXP-FIN-5`, `MANUAL_DONE`), and `SHP-105.finishedCount === 1`. A row with `shipmentId: ''` appears in no group.
- `getAvailableBatchScopes`: `EXP-DIRECT-1` → `['BILL_ONLY']`. `EXP-CHA-1` → `['BILL_AND_CHA', 'BILL_ONLY']`. `EXP-CHA-2` (Bill `PUSHED`, CHA `FAILED`) → `['CHA_ONLY']`. `EXP-MAP-3` → `[]`. `EXP-FIN-5` → `[]`.
- `{billStatus: 'XML_EXPORTED'}` on a direct row: LIVE → `['BILL_ONLY']`, XML → `[]`. On a CHA row with `chaStatus: ''`: XML → `['CHA_ONLY']`.
- `{chaStatus: 'UNKNOWN'}` on a CHA row with Bill `''` → `[]` (blocks both). `{billStatus: 'INCIDENT'}` → `[]`.
- CHA row with Bill `FAILED`, CHA `MANUAL_DONE` → `['BILL_ONLY']`.
- `isRowBulkSelectable(EXP-LEGACY-4, 'LIVE') === false` while `isRowSelectableForBatch(EXP-LEGACY-4, 'LIVE') === true`.
- `countBatchVouchers([{scope:'BILL_AND_CHA'},{scope:'BILL_ONLY'},{scope:'CHA_ONLY'},{scope:'NONE'}]) === 4`.
- `findUnselectedEarlierChaMembers(EXP-CHA-2, shp102Rows, new Set(['EXP-CHA-2']))` → `[EXP-CHA-1]`. With `new Set(['EXP-CHA-1','EXP-CHA-2'])` → `[]`.

- [ ] **Step 3: Run to verify failure**

Run: `cd frontend && npm test -- src/components/tally/tally-expense-helpers.test.ts`
Expected: FAIL (`groupExpenseRowsByShipment` is not exported).

- [ ] **Step 4: Implement the helpers in `tally-expense-helpers.ts`** following the scope rules above.

- [ ] **Step 5: Run to verify pass**

Run: `cd frontend && npm test -- src/components/tally/tally-expense-helpers.test.ts src/pages/TallyExpenses.test.tsx`
Expected: PASS.

- [ ] **Step 6: Commit**

```powershell
git add frontend/src/components/tally/tally-expense-helpers.ts frontend/src/components/tally/tally-expense-helpers.test.ts frontend/src/pages/__fixtures__/tally-expense-fixtures.ts frontend/src/pages/TallyExpenses.test.tsx
git commit -m "feat(tally): add shipment grouping and batch scope helpers for expense vouchers"
```

---

### Task 2: Extract Shared `TallyExpenseVoucherEditor` & Request Utilities

**Files:**
- Create: `frontend/src/components/tally/tally-expense-preview-utils.ts`
- Create: `frontend/src/components/tally/tally-expense-preview-utils.test.ts`
- Create: `frontend/src/components/tally/TallyExpenseVoucherEditor.tsx`
- Modify: `frontend/src/components/tally/TallyExpensePreviewDialog.tsx`

**Interfaces:**
- Consumes: `TallyVoucherPreview`, `TallyExpenseLog`, `TallySafetyReport`, `TallyExpenseBillAllocOverride`, `TallyExpensePushRequest` from `@/services/tally-service`; `ExpenseEntryKind`, `formatWholeINR` from `./tally-expense-helpers`.
- Produces in `tally-expense-preview-utils.ts` (moved, behavior unchanged):
  - `EditableExpenseVoucherFields`, `emptyExpenseEdits()`, `editsFromVoucherPreview(preview?)`, `allocOverrideKey(ledger, refNo)`, `CHECK_STATUS_VARIANT`, `PURPOSE_BADGE_VARIANT`
  - `export function buildExpensePushRequest(p: { expenseInvoiceId: string; kind: ExpenseEntryKind; preview?: TallyVoucherPreview | null; edits: EditableExpenseVoucherFields; billEdits?: EditableExpenseVoucherFields; billLog?: TallyExpenseLog | null; dropAllocOverrides?: boolean }): TallyExpensePushRequest`. This is today's `buildRequest`: for CHA, `billVoucherDate` = persisted Bill date when `billLog` is `PUSHED`/`MANUAL_DONE`, else `billEdits.voucherDate`. `expectedSourceHash = preview?.sourceHash ?? ''`. `dropAllocOverrides` omits `billAllocationOverrides` so AUTO resolution runs at push time.
  - `export function findDuplicateVoucherNumbers(entries: { key: string; voucherNumber: string }[]): Set<string>`: case-insensitive, trimmed, blanks ignored; returns the keys involved in a clash.
- Produces in `TallyExpenseVoucherEditor.tsx`:
  - `TallyExpenseVoucherEditorProps` = the draft's props plus `idPrefix?: string` (default `'exp'`), `refTypeLocked?: boolean`, `refTypeLockedNote?: string`, `fieldErrors?: Partial<Record<'voucherDate' | 'voucherNumber', string>>`
  - `export function TallyExpenseVoucherEditor(props: TallyExpenseVoucherEditorProps)`

- [ ] **Step 1: Baseline**

Run: `cd frontend && npm test -- src/pages/TallyExpenses.test.tsx`
Expected: PASS. Note the test count.

- [ ] **Step 2: Write failing tests in `tally-expense-preview-utils.test.ts`**

- `buildExpensePushRequest` for CHA with `billLog.status = 'PUSHED'`, `billLog.voucherDate = '2026-10-14'` and `billEdits.voucherDate = '2026-10-20'` → `billVoucherDate === '2026-10-14'`. With no `billLog` → `'2026-10-20'`. For Bill → `billVoucherDate === undefined`.
- With one alloc override and `dropAllocOverrides: true` → `billAllocationOverrides === undefined`.
- `findDuplicateVoucherNumbers([{key:'a',voucherNumber:'640'},{key:'b',voucherNumber:' 640 '},{key:'c',voucherNumber:''}])` → `Set{'a','b'}`.

- [ ] **Step 3: Run to verify failure**, then create both files, moving code out of `TallyExpensePreviewDialog.tsx`. The editor holds the editable header, AUTO Ref Resolution hint, Dr/Cr table with multi-`billAllocations` sub-rows and `New Ref`/`Agst Ref` selects, and the 5-check safety panel, keeping the same `aria-label`s. Element `id`s become `${idPrefix}-…` so that with the default `'exp'` the existing ids are unchanged. `refTypeLocked` disables the RefType selects and shows `refTypeLockedNote`.

- [ ] **Step 4: Refactor `TallyExpensePreviewDialog.tsx`** to render `<TallyExpenseVoucherEditor />` and import the utils. Log/manual controls (Current Log Status, Verify in Tally, Reset Push Lock, Mark as Done Manually, Undo Manual Done) stay in the dialog.

- [ ] **Step 5: Verify zero regressions**

Run: `cd frontend && npm run type-check && npm test -- src/pages/TallyExpenses.test.tsx src/components/tally/tally-expense-preview-utils.test.ts`
Expected: PASS, 0 TS errors, same test count as Step 1 plus the new utils tests.

- [ ] **Step 6: Commit**

```powershell
git add frontend/src/components/tally/tally-expense-preview-utils.ts frontend/src/components/tally/tally-expense-preview-utils.test.ts frontend/src/components/tally/TallyExpenseVoucherEditor.tsx frontend/src/components/tally/TallyExpensePreviewDialog.tsx
git commit -m "refactor(tally): extract shared TallyExpenseVoucherEditor and preview utilities"
```

---

### Task 3: Shipment Selector & Shipment Expense Table (`TallyShipmentExpensesPanel.tsx`)

**Files:**
- Create: `frontend/src/components/tally/TallyShipmentExpensesPanel.tsx`
- Create: `frontend/src/components/tally/TallyShipmentExpensesPanel.test.tsx` (renders the panel directly with fixture rows, so it passes inside this task)

**Interfaces:**
- Consumes: Task 1 helpers and types; `getExpenseEntryStatusMeta`, `formatWholeINR`; `SearchableCombobox`, `ComboboxOption` from `@/components/ui/searchable-combobox`.
- Produces:
  - `export interface SelectedBatchExpenseItem { row: TallyExpenseQueueRow; scope: Exclude<BatchPushScope, 'NONE'> }`
  - `export interface TallyShipmentExpensesPanelProps { rows: TallyExpenseQueueRow[]; canPush: boolean; mode: BatchRunMode; selectedShipmentId: string; onSelectShipmentId: (id: string) => void; onOpenSinglePreview: (expenseInvoiceId: string) => void; onOpenBatchPreview: (shipment: ShipmentExpenseGroup, items: SelectedBatchExpenseItem[]) => void }`
  - `export function TallyShipmentExpensesPanel(props)`

Panel behavior:
1. **Shipment picker:** `SearchableCombobox` (`ariaLabel="Select shipment"`). Option `label` = `shipmentInvoiceNo`. `sublabel` = `BOE {beNumber} · {shipmentMode} · {supplierShortName || supplierName} · {actionableCount} ready / {finishedCount} done`, or `No BOE` when the BOE number is blank. `keywords` include BOE, supplier names and `shipmentId`. With no shipment selected, show the first 5 groups with `actionableCount > 0` as one-click buttons.
2. **Header card:** Shipment Invoice No & Date, Mode, BOE No & Date, Supplier, invoice count, Total Net Payable (INR), and a `All Invoices (N)` / `Pushable Only (M)` toggle (default All).
3. **Table:** per-row checkbox (`aria-label="Select {invoiceNo}"`, disabled when `!canPush || !isRowSelectableForBatch(row, mode)`, with the reason in `title`). Then Vendor Invoice & Date with Eligibility/Mapping/Legacy badges, Service Provider + `CHA 377A · 1 of 2` badge, Push Scope (a `Select` when `getAvailableBatchScopes` has 2 entries, otherwise a static badge), Base/GST/TDS/Net, Bill & CHA status badges, Drift badge, and a **Single Preview** button. The header checkbox and **Select All Ready** use `isRowBulkSelectable`.
4. **Group-order warning:** for each selected row where `findUnselectedEarlierChaMembers` is non-empty, show inline `Earlier invoice in CHA {chaReimburseInvoiceNo} ({n} of {count}) is not selected — push the group in order.` with an **Add** button that selects the earlier selectable members.
5. **Action bar:** `{x} invoice(s) • {y} voucher(s) • Net ₹{z}`, **Clear**, and a primary button labeled `Preview & Push Selected` (LIVE) or `Preview & Export Selected` (XML), enabled when the selection is non-empty. Items are passed ordered by `groupExpenseRowsByCha`.
6. **State hygiene:** selection and scope overrides are keyed by `expenseInvoiceId`. They are cleared when `selectedShipmentId` changes. Whenever `rows` changes, they are pruned to ids that are still selectable, and an override that is no longer in `getAvailableBatchScopes` falls back to the default.

- [ ] **Step 1: Write failing tests** (`TallyShipmentExpensesPanel.test.tsx`)

1. With `selectedShipmentId='SHP-102'`, rows `EXP-CHA-1` and `EXP-CHA-2` render. With `'SHP-105'`, `EXP-FIN-5` renders with a disabled checkbox.
2. `EXP-MAP-3` (in `SHP-103`) has a disabled checkbox. `EXP-LEGACY-4` can be ticked individually, but **Select All Ready** does not tick it.
3. Ticking `EXP-CHA-2` alone shows the group-order warning. Clicking **Add** ticks `EXP-CHA-1`. **Preview & Push Selected** calls `onOpenBatchPreview` with items `[{EXP-CHA-1, 'BILL_AND_CHA'}, {EXP-CHA-2, 'CHA_ONLY'}]` and the bar shows `2 invoice(s) • 3 voucher(s)`.
4. Changing `EXP-CHA-1` scope to `Bill Only` updates the count from 3 to 2.
5. Re-rendering with `rows` where `EXP-CHA-1` is now `billStatus:'PUSHED', chaStatus:'PUSHED'` drops it from the selection (`1 invoice(s)`). Changing `selectedShipmentId` clears the selection.
6. `canPush=false` disables all checkboxes, and **Single Preview** stays enabled. With `mode='XML'`, the button label is `Preview & Export Selected`.

- [ ] **Step 2: Run to verify failure**

Run: `cd frontend && npm test -- src/components/tally/TallyShipmentExpensesPanel.test.tsx`
Expected: FAIL (module not found).

- [ ] **Step 3: Implement `TallyShipmentExpensesPanel.tsx`** as described above.

- [ ] **Step 4: Run to verify pass**

Run: `cd frontend && npm run type-check && npm test -- src/components/tally/TallyShipmentExpensesPanel.test.tsx`
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add frontend/src/components/tally/TallyShipmentExpensesPanel.tsx frontend/src/components/tally/TallyShipmentExpensesPanel.test.tsx
git commit -m "feat(tally): add TallyShipmentExpensesPanel for shipment-wise expense selection"
```

---

### Task 4: Batch Preview, Safety Check, Push & Export Dialog (`TallyBatchExpensePreviewDialog.tsx`)

**Files:**
- Create: `frontend/src/components/tally/TallyBatchExpensePreviewDialog.tsx`
- Create: `frontend/src/components/tally/TallyBatchExpensePreviewDialog.test.tsx`

**Interfaces:**
- Consumes: `SelectedBatchExpenseItem` (Task 3); `ShipmentExpenseGroup`, `BatchRunMode`, `getAvailableBatchScopes`, `findRelevantExpenseLog`, `downloadXmlText`, `outcomeBannerVariant`, `formatWholeINR` (Task 1 / existing); everything from `tally-expense-preview-utils.ts` and `TallyExpenseVoucherEditor` (Task 2); `tallyService`, `isWaitingForCompanySwitchError`.
- Produces:
  - `export type BatchItemRunStatus = 'IDLE' | 'RUNNING' | 'PUSHED' | 'EXPORTED' | 'PARTIAL' | 'FAILED' | 'BLOCKED' | 'UNKNOWN' | 'SKIPPED' | 'NOT_RUN'`
  - `export interface TallyBatchExpensePreviewDialogProps { open; onOpenChange; shipment: ShipmentExpenseGroup | null; items: SelectedBatchExpenseItem[]; settings?: TallySettings | null; onMutated?: () => void; onOpenSinglePreview?: (expenseInvoiceId: string) => void; onCompanySwitchWaitDetected?: () => void }`
  - `export function TallyBatchExpensePreviewDialog(props)`

Per-item state, keyed by `expenseInvoiceId`: `scope`, `previews`, `loadError`, `included` (default true), `linkBillAndCha` (default true), `edits: Record<ExpenseEntryKind, EditableExpenseVoucherFields>`, `safety: Record<ExpenseEntryKind, TallySafetyReport | null>`, `runStatus: BatchItemRunStatus`, `runMessage`, `billOutcome`, `chaOutcome`.

Behavior:
- **Load:** fetch previews for all items with a `loadSeqRef` cancellation guard (`Promise.all` is fine here because it reads only). An item whose preview fails to load is shown with its error and set to `included: false`.
- **Layout:** a list of invoices on the left (include checkbox, scope, status badge) and **one** `TallyExpenseVoucherEditor` for the active invoice on the right (`idPrefix={'batch-' + expenseInvoiceId}`). For `BILL_AND_CHA` it shows Bill/CHA tabs plus the link toggle; on the CHA tab while Bill is unpushed it uses `hideSafetyCheckButton` and the verbatim CHA note.
- **Provisional CHA ref:** when an earlier member of the same `chaGroupKey` is included and not yet `PUSHED`/`EXPORTED`, the CHA editor gets `refTypeLocked` plus the verbatim provisional-ref note, and the CHA request is built with `dropAllocOverrides: true`.
- **Apply Date to All** (`aria-label="Batch voucher date"`): sets `voucherDate` on included, open entries (CHA follows when `linkBillAndCha`). It skips a CHA entry whose effective Bill date (persisted log date for `CHA_ONLY`) is after the new date, and reports `Skipped {n} CHA entr(y/ies): date before Expense Bill date`. It clears all safety reports.
- **Duplicate voucher numbers:** `findDuplicateVoucherNumbers` across all included entries. A clash shows `fieldErrors.voucherNumber = 'Duplicate voucher number in this batch'` and disables Run Safety Checks / Push / Export.
- **Run Safety Checks (All):** run sequentially on each included item's checkable entry (`EXPENSE_BILL` for `BILL_AND_CHA`/`BILL_ONLY`, `EXPENSE_CHA_REIMB` for `CHA_ONLY`). PASS/WARN/BLOCK appear per invoice. A blocked invoice can be un-included.
- **Push gate:** `canPush && livePushEnabled && included.length > 0 && no duplicates && every included item's checkable entry has safety.canPush === true`. Any edit clears that item's report.
- **Confirm step:** a `Dialog` reading `Push {n} voucher(s) for {m} invoice(s), Net ₹{total}, to Tally company "{settings.tallyCompanyName}"?` with **Push** and **Cancel** buttons.
- **Run loop** (sequential, ordered by `items`; `stopRequestedRef` is checked before each item):
  - Item in a `failedChaGroupKeys` group → `SKIPPED` with `Skipped because an earlier invoice sharing CHA {chaReimburseInvoiceNo} did not finish.`
  - `BILL_AND_CHA` → `pushBothExpenseVouchers(billReq, chaReq)`. `allSucceeded` → `PUSHED`. Otherwise Bill `PUSHED` → `PARTIAL`, else use the Bill status (`FAILED`/`BLOCKED`/`UNKNOWN`).
  - `BILL_ONLY` / `CHA_ONLY` → `pushExpenseVoucher(req)`, with the status taken from the result.
  - Any non-`PUSHED` result on a row with `chaGroupKey` → add the key to `failedChaGroupKeys`.
  - Any `UNKNOWN` (Bill or CHA) or a thrown error → stop, and mark the rest `NOT_RUN`. On `isWaitingForCompanySwitchError` also call `onCompanySwitchWaitDetected`.
  - After the loop, even when it stopped: call `onMutated()` once and show a summary toast and banner (`{pushed} pushed, {partial} partial, {failed} failed/blocked, {skipped} skipped, {notRun} not run`).
- **Close guard:** while running, `onOpenChange(false)` is ignored and the close button is disabled. **Stop after current** sets `stopRequestedRef`.
- **Retry Failed:** re-fetch previews for items in `PARTIAL`/`FAILED`/`BLOCKED`/`SKIPPED`/`NOT_RUN`, recompute scope from the fresh logs (`PARTIAL` → `CHA_ONLY`), clear their safety reports, and require Run Safety Checks again. `UNKNOWN` items are not retryable here; they get an **Open Single Preview** link for Verify in Tally.
- **Export Selected XMLs** (`!livePushEnabled`): same loop, gate and skip/stop rules, using `exportExpenseVoucherXml` for Bill and then CHA (for `BILL_AND_CHA`). Download each file with `downloadXmlText(res.fileName, res.xmlContent)`. A failed Bill export skips that item's CHA export and adds the group key.

- [ ] **Step 1: Write failing tests** (`TallyBatchExpensePreviewDialog.test.tsx`; mock `tallyService` as `TallyExpenses.test.tsx` does, using the shared fixtures)

1. Opening with `[EXP-CHA-1 BILL_AND_CHA, EXP-DIRECT-1 BILL_ONLY]` calls `previewExpenseVouchers` twice and lists both with their scope labels.
2. **Apply Date to All** `2026-12-01` sets both Bill dates. For `EXP-CHA-2 CHA_ONLY` with a persisted Bill log dated `2026-12-05`, the CHA date is left unchanged and the skip message appears.
3. **Run Safety Checks (All)** calls `runExpenseSafetyCheck` with `entryKind: 'EXPENSE_BILL'` for `EXP-CHA-1` and `'EXPENSE_CHA_REIMB'` for `EXP-CHA-2`, one call at a time (assert that the second call starts after the first resolves). Push stays disabled until every report is `canPush: true`.
4. A happy push goes through the confirm dialog. `pushBothExpenseVouchers` is called for `EXP-CHA-1` before `pushExpenseVoucher` for `EXP-DIRECT-1`. `onMutated` is called once.
5. **CHA group guard:** `EXP-CHA-1` returns Bill `PUSHED`, CHA `FAILED` → `EXP-CHA-2` is `SKIPPED` and not called, and an unrelated `EXP-DIRECT-1` placed after it is still pushed.
6. **UNKNOWN stop (Review Focus 1):** `[EXP-DIRECT-1, EXP-CHA-1, EXP-DIRECT-2]` (`EXP-DIRECT-2` is a copy of `EXP-DIRECT-1` with a new id). `EXP-DIRECT-1` returns `UNKNOWN`, so neither later item is called, both are `NOT_RUN`, and the banner mentions Verify in Tally.
7. **Retry after partial (Review Focus 2):** after test 5's state, **Retry Failed** re-fetches `EXP-CHA-1` previews (logs now show Bill `PUSHED`), shows scope `CHA Only` and, after the safety check, calls `pushExpenseVoucher` with `entryKind: 'EXPENSE_CHA_REIMB'`. `pushBothExpenseVouchers` is not called again.
8. **Duplicates (Review Focus 4):** setting voucher number `640` on two included Bill entries shows `Duplicate voucher number in this batch` twice and disables both Run Safety Checks and Push.
9. **Close guard (Review Focus 5):** with `pushBothExpenseVouchers` pending, pressing Escape keeps the dialog open. Clicking **Stop after current** and then resolving the call leaves the next item `NOT_RUN`.
10. **Provisional ref:** with `EXP-CHA-1` and a second group member both `BILL_AND_CHA`, the second member's CHA RefType select is disabled with the verbatim note, and its CHA request has no `billAllocationOverrides`.
11. **Phase 1a:** with `livePushEnabled: false`, Push is absent or disabled with the Phase 1a banner. **Export Selected XMLs** calls `exportExpenseVoucherXml` in the order Bill(`EXP-CHA-1`), CHA(`EXP-CHA-1`), Bill(`EXP-DIRECT-1`), and `downloadXmlText` 3 times.
12. A thrown `isWaitingForCompanySwitchError` calls `onCompanySwitchWaitDetected` and stops the run.

- [ ] **Step 2: Run to verify failure**

Run: `cd frontend && npm test -- src/components/tally/TallyBatchExpensePreviewDialog.test.tsx`
Expected: FAIL (module not found).

- [ ] **Step 3: Implement `TallyBatchExpensePreviewDialog.tsx`** as described above.

- [ ] **Step 4: Run to verify pass**

Run: `cd frontend && npm run type-check && npm test -- src/components/tally/TallyBatchExpensePreviewDialog.test.tsx`
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add frontend/src/components/tally/TallyBatchExpensePreviewDialog.tsx frontend/src/components/tally/TallyBatchExpensePreviewDialog.test.tsx
git commit -m "feat(tally): add batch expense preview, safety check, push and XML export dialog"
```

---

### Task 5: Integrate `By Shipment` into `TallyExpensesPage.tsx`

**Files:**
- Modify: `frontend/src/pages/TallyExpensesPage.tsx`
- Modify: `frontend/src/pages/TallyExpenses.test.tsx`

**Interfaces:**
- Consumes: `TallyShipmentExpensesPanel`, `SelectedBatchExpenseItem`, `TallyBatchExpensePreviewDialog`, `ShipmentExpenseGroup`, `BatchRunMode`.
- Produces: `viewMode: 'ALL' | 'BY_SHIPMENT'`; `?shipmentId=` support; `batchDialogState: { shipment: ShipmentExpenseGroup; items: SelectedBatchExpenseItem[] } | null`.

Behavior:
- `viewMode` starts as `'BY_SHIPMENT'` when `searchParams.get('shipmentId')` is set and `expenseInvoiceId` is not. Otherwise it is `'ALL'`.
- `selectedShipmentId` stays in sync with `?shipmentId=` (`replace: true`). Switching to `All Invoices` removes the param.
- `Tabs` sit below the KPI cards. `All Invoices` renders the current queue and the finished table unchanged. `By Shipment` renders the panel with the **full `rows`**, `mode={settings?.livePushEnabled ? 'LIVE' : 'XML'}` and `canPush`. The search/status/mode/legacy/finished filter bar shows only in `All Invoices`.
- The batch dialog gets `onMutated={() => void loadQueue(true)}`, `onOpenSinglePreview={(id) => { setBatchDialogState(null); handleOpenPreview(id); }}` and `onCompanySwitchWaitDetected={() => setWaitingForCompanySwitch(true)}`.

- [ ] **Step 1: Write failing page tests** in `TallyExpenses.test.tsx`

1. Default load renders `All Invoices`, and all existing tests stay green.
2. Click `By Shipment` → pick `DEVP/INZI260730-01` → tick `EXP-CHA-1` → `Preview & Push Selected` → batch dialog opens → run safety checks → confirm push (`livePushEnabled: true`). `pushBothExpenseVouchers` is called, and `listEligibleExpenseInvoices` is called again after the push.
3. `renderTallyExpenses('/tally-expenses?shipmentId=SHP-102')` opens `By Shipment` with `SHP-102` selected.
4. With `Hide finished` ON (the default), `?shipmentId=SHP-105` still lists `EXP-FIN-5` (filters are ignored).
5. `?shipmentId=SHP-102&expenseInvoiceId=EXP-CHA-1` opens the single preview dialog and stays on `All Invoices`.

- [ ] **Step 2: Run to verify failure**

Run: `cd frontend && npm test -- src/pages/TallyExpenses.test.tsx`
Expected: FAIL (no `By Shipment` tab).

- [ ] **Step 3: Implement the page changes** as described above.

- [ ] **Step 4: Full verification**

Run: `cd frontend && npm run type-check && npm test`
Expected: PASS (0 TS errors, all suites green).
Run: `git diff --stat -- backend readonly_guard_dev.go readonly_guard_prod.go`
Expected: no output.

- [ ] **Step 5: Manual check in the desktop app (Wails webview) against a Tally test company**

- Phase 1a: export 3 invoices and confirm all 3 XML downloads arrive (the webview may block repeated downloads; if it does, record that and raise it before release rather than working around it in this plan).
- Phase 1b: push a shipment that has a shared CHA invoice (`1 of 2`, `2 of 2`). Confirm `377A` ends up `New Ref` on the first voucher and `Agst Ref` on the second in Tally.

- [ ] **Step 6: Commit**

```powershell
git add frontend/src/pages/TallyExpensesPage.tsx frontend/src/pages/TallyExpenses.test.tsx
git commit -m "feat(tally): integrate By Shipment expense selection and batch push in TallyExpensesPage"
```
