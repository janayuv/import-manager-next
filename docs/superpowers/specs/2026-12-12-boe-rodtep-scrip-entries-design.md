# Design: Multi-Scrip RoDTEP Entry & ICEGATE BOE PDF Extraction

**Date:** 2026-12-12  
**Status:** Implemented (with review corrections — see §6)  
**Approach:** Approach 1 — Structured RoDTEP Scrip-Part Entries in `BOECalcParams` with Atomic Ledger Sync on Save

---

## 1. Intent & Why

In Indian Customs ICEGATE Bills of Entry (BOE), importers frequently utilize **multiple RoDTEP electronic duty-credit scrips** in a single BOE, and a **single scrip** can also be split across **multiple invoice line items (Part Numbers)**—as recorded in ICEGATE **`F. LICENCE DETAILS`** (`1.INVSNO`, `2.ITMSNO`, `3.LIC SLNO`, `4.LIC NO`, `5.LIC DATE`, `6.CODE = RD`, `7.PORT`, `8.DEBIT VALUE`, `11.DEBIT DUTY`).

Today, the BOE Duty Calculation Engine (`BOEEntryPage.tsx` / `duty_calc.go`) only provides a single numeric `rodtepScripBalance` field that proportionally distributes one aggregate amount across `Rodtep` items. It cannot:
- Track which specific RoDTEP scrip(s) debited which Part Number(s) and for what exact INR amount.
- Enforce per-scrip available balance or per-part Gross BCD caps.
- Automatically synchronize BOE RoDTEP utilization with the `rodtep_scrips`, `rodtep_allocations`, and `rodtep_debit_ledger` tables.
- Extract RoDTEP scrip debits from uploaded ICEGATE BOE PDFs in **Upload BOE PDF & Update Calculation**.

---

## 2. Goals, Non-Goals & Constraints

### Goals
1. **CEPA-style RoDTEP Scrip Entry Panel in BOE Duty Calculation Engine:**
   - Replace the single flat balance box with a structured multi-row **RoDTEP Electronic Scrip Debit Details** section allowing many-to-many mapping (`Scrip <-> Part No.`).
   - Strictly select scrips from the **RoDTEP Scrips Master** (`rodtep_scrips`, no manual free-text scrip entry).
2. **Exact Per-Part Duty Calculation & Dual Validations:**
   - Sum RoDTEP debits per line item (`itemId` / `partNumber`) to compute exact `RoDTEPUtilized` and `BCDCashPayable`, automatically setting lines with debits to `CalculationMethod = "Rodtep"`, while continuing to compute SWS & IGST on Gross BCD.
   - **Per-Part Validation:** Block save if any part's total debited RoDTEP exceeds that part's Gross BCD (`> grossBCD + 0.05` INR rounding tolerance).
   - **Per-Scrip Validation:** Block save if any scrip's total debited amount across the BOE exceeds its live available balance in `rodtep_scrips` (accounting for allocations/debits already held by the same `boeId` during edits).
3. **Automatic RoDTEP Ledger Synchronization:**
   - On `SaveCalculation` (when `boeId` is linked), atomically synchronize `rodtep_allocations` and `rodtep_debit_ledger` inside the same database transaction, supporting idempotent re-saves, edits, removals, and First-Copy → Final/OOC upgrades.
4. **Upload BOE PDF & Update Calculation (`F. LICENCE DETAILS` Extraction):**
   - Extract all `CODE = RD` rows from `F. LICENCE DETAILS` in both the deterministic ICEGATE parser (`icegate_parser.go`) and AI fallback (`ai/service.go`), map `(invSNo, itmSNo)` to matched shipment Part Numbers, and match `LIC NO` against `rodtep_scrips`.
5. **Reconciled BOE View & Exports:**
   - Display the scrip-part RoDTEP breakdown in `ViewReconciledBoeDialog.tsx` and export it in Excel (`exportBOEExcel`) and PDF (`exportBOEPdf`).

### Non-Goals
- **No manual/unregistered scrip creation inside BOE Duty Calculator:** Operators must register new scrips in **RoDTEP Scrips** (`RoDTEPScripsPage.tsx`) before selecting or saving them in a BOE calculation.
- **No FIFO auto-selection:** Scrip selection and per-part amounts remain strictly explicit (either chosen by operator or extracted from the BOE PDF).
- **No breaking schema migration on `boe_calculations`:** Existing saved `form_values_json` records with only `rodtepScripBalance` continue to calculate and display unchanged.

### Constraints
- **1 MB Payload Guard:** `SaveCalculation` enforces `MaxBOEPayloadBytes = 1,048,576`. Entries must stay compact.
- **SQLite Conservation Invariants (`0020_rodtep_scrip_management.sql`):**
  - `confirmed_balance_paise = opening_balance_paise - confirmed_utilized_paise + reversal_recredit_paise`
  - `confirmed_balance_paise >= pending_allocated_paise`
  - `rodtep_debit_ledger` `DEBIT_CONFIRMED` rows require non-empty `icegate_transaction_ref` OR `supporting_doc_ref` (and `icegate_transaction_ref` has a partial unique index when non-empty).
  - `rodtep_allocations.boe_id` is `NOT NULL REFERENCES boe_details(id)`.
- **Wails v3 Bindings:** Any changes to Go structs in `backend/models/boe.go` require regenerating TypeScript bindings via `wails3 generate bindings`.

---

## 3. Architecture & Component Design

### 3.1 Backend Data Models (`backend/models/boe.go`, `backend/pkg/finance/customs/duty/duty_calc.go`)

1. **`BOERoDTEPDebitEntry`** (in `models/boe.go`, mirrored as `DutyRoDTEPEntry` in `duty` package):
   ```go
   type BOERoDTEPDebitEntry struct {
       ID             string  `json:"id"`
       ScripID        string  `json:"scripId"`
       ScripNumber    string  `json:"scripNumber"`
       ScripPortCode  string  `json:"scripPortCode,omitempty"`
       LicDate        string  `json:"licDate,omitempty"`
       ItemID         string  `json:"itemId"`
       PartNumber     string  `json:"partNumber"`
       DebitValueINR  float64 `json:"debitValueInr,omitempty"`
       DebitAmountINR float64 `json:"debitAmountInr"`
       Remarks        string  `json:"remarks,omitempty"`
   }
   ```
   - Add `RoDTEPEntries []BOERoDTEPDebitEntry` (`json:"rodtepEntries,omitempty"`) to `BOECalcParams`.
   - Retain `RoDTEPScripBalance float64` on `BOECalcParams`. When `len(RoDTEPEntries) > 0`, `CalculateDuties` treats the sum of `DebitAmountINR` as the effective total scrip utilization and ignores legacy proportional apportionment.

2. **Validation Flags on `BOECalculationResult` / `DutyCalculationResult`:**
   - Add `HasBlockingRoDTEPOverrun bool` (`json:"hasBlockingRoDtepOverrun"`) and `RoDTEPValidationErrors []string` (`json:"rodtepValidationErrors,omitempty"`).
   - Add `RoDTEPDebitDiscrepancy bool` (`json:"rodtepDebitDiscrepancy,omitempty"`) on `BOECalcLineResult` / `LineDutyResult`.

3. **Parsed BOE Models (`models/boe.go`):**
   - Add `ParsedBOELicenceDebit`:
     ```go
     type ParsedBOELicenceDebit struct {
         InvoiceSrNo   int     `json:"invoiceSrNo"`
         ItemSrNo      int     `json:"itemSrNo"`
         LicSrNo       int     `json:"licSrNo"`
         LicNo         string  `json:"licNo"`
         LicDate       string  `json:"licDate"`
         SchemeCode    string  `json:"schemeCode"` // e.g. "RD"
         PortCode      string  `json:"portCode"`   // e.g. "INMAA4"
         DebitValueINR float64 `json:"debitValueInr"`
         Quantity      float64 `json:"quantity"`
         Unit          string  `json:"unit"`
         DebitDutyINR  float64 `json:"debitDutyInr"`
     }
     ```
   - Add `RoDTEPDebits []ParsedBOELicenceDebit` (`json:"rodtepDebits,omitempty"`) to `ParsedBOEDocument`.

---

### 3.2 Duty Calculation Engine (`backend/pkg/finance/customs/duty/duty_calc.go`, `backend/services/boe_entry/calculator.go`)

1. **Line-Level RoDTEP Assignment (`len(params.RoDTEPEntries) > 0`):**
   - Validate every entry has `DebitAmountINR >= 0` (reject negative values).
   - Match each entry with `DebitAmountINR > 0` to a line item:
     - First match by `ItemID` (if non-empty and unique in `LineItems`).
     - Fallback match by normalized `PartNumber` (`strings.ToUpper(strings.TrimSpace(...))`).
     - If an entry matches no line item, record an error in `RoDTEPValidationErrors` and set `HasBlockingRoDTEPOverrun = true` (unmapped part).
   - Any line item with `lineRoDTEPSum > 0` is treated as `MethodRoDTEP` for duty calculation (and in `calculator.go`, its `CalculationMethod` output is `"Rodtep"`).
   - Note on `bcdRate`: in `duty_calc.go`, if `method == MethodRoDTEP && it.BOEBCDRate == 0`, it already falls back to `it.ActualBCDRate` so `GrossBCD` is computed at tariff rate before subtracting scrip debit.
   - **Per-Part Cap Check:**
     - `lineRoDTEP := round2(lineRoDTEPSum)` (2 decimals to preserve ICEGATE values like `1.01`, `54244.48`).
     - If `lineRoDTEP > round2(grossBCD) + 0.05`:
       - Set `line.RoDTEPDebitDiscrepancy = true`, `res.HasBlockingRoDTEPOverrun = true`, and append `"Part <partNumber>: RoDTEP debited (₹X) exceeds Gross BCD (₹Y)"` to `RoDTEPValidationErrors`.
     - `lineBCDCash = math.Max(0, round2(grossBCD - lineRoDTEP))`
     - `lineCashDuty = round2(lineBCDCash + swsVal + igstVal + otherDuties)`
     - Note: SWS (`swsBase = grossBCD + otherDuties`) and IGST (`igstBase = av + grossBCD + swsVal + otherDuties`) remain strictly based on `grossBCD` per CBIC rules.
   - **Container-Split / Duplicate Part Rows (Builder Call):**
     - When an entry specifies `ItemID`, it maps 1:1 to that exact `LineItem`.
     - When `UploadBoeDialog` maps a consolidated `(invoiceSrNo, itemSrNo)` row from `F. LICENCE DETAILS` onto multiple container-split `LineItems` sharing the same `PartNumber`, it prorates `DebitDutyINR` across those matching split rows by their share of `GrossBCD` (or `Quantity * UnitPrice` if `GrossBCD` is 0), adjusting the final split row by the rounding remainder so total paise equals `DebitDutyINR` exactly.
   - **Header Totals:**
     - `res.RoDTEPScripUtilized = roundWhole(totalLineRoDTEPSum)`
     - `res.BCDCashTotal = math.Max(0, roundWhole(grossBCDSum - totalLineRoDTEPSum))`
     - `res.CashCustomsDutyTotal = math.Max(0, roundWhole(res.BCDCashTotal + res.SWSTotal + res.IGSTTotal + res.OtherCustomsDutiesTotal + res.Interest + res.RoundOffAdjustment))`

2. **Legacy Fallback (`len(params.RoDTEPEntries) == 0`):**
   - Existing `RoDTEPScripBalance` behavior remains untouched so all existing unit tests and legacy records behave identically.

---

### 3.3 Scrip Balance Validation & Automatic Ledger Sync (`backend/services/boe_entry/service.go` & `backend/services/rodtep/service.go`)

Add a dedicated, transaction-safe sync helper on `rodtep.Service` (or shared repository/service method injected into `boe_entry.Service` in `bootstrap.go`):

`SyncBOEDebitEntries(tx *sql.Tx, boeID string, operatorUserID string, operatorName string, entries []models.BOERoDTEPDebitEntry, finalizeConfirmed bool) error`

#### A. Validation Rules (in `SaveCalculation` before DB writes, and re-verified inside `tx`)
When `len(params.RoDTEPEntries) > 0`:
1. **No Manual Scrips:** Every entry with `DebitAmountINR > 0` must have a non-empty `ScripID` that exists in `rodtep_scrips` (`deleted_at IS NULL`).
2. **Aggregate by `ScripID`:** Sum `debitPaise = round(DebitAmountINR * 100)` across all rows sharing the same `ScripID` (since one scrip can appear on multiple parts in the same BOE).
3. **Live Available Balance Check (Edit-Safe):**
   - For each `ScripID`, fetch `confirmed_balance_paise`, `pending_allocated_paise`, `status`, `expiry_date`, `scrip_number`.
   - If `boeID != ""`, compute `heldByThisBOEPaise`:
     - `pendingByThisBOE`: `SUM(allocated_amount_paise - confirmed_amount_paise - released_amount_paise)` from `rodtep_allocations` where `boe_id = ? AND scrip_id = ? AND status IN ('ALLOCATED','PARTIALLY_CONFIRMED')`.
     - `confirmedByThisBOE`: `SUM(CASE WHEN tx_type='DEBIT_CONFIRMED' THEN amount_paise ELSE -amount_paise END)` from `rodtep_debit_ledger` where `boe_id = ? AND scrip_id = ?`.
   - `effectiveAvailablePaise = (confirmed_balance_paise - pending_allocated_paise) + pendingByThisBOE + confirmedByThisBOE`.
   - Require `desiredPaise <= effectiveAvailablePaise`; otherwise block save with `"save blocked: scrip <scripNumber> debit (₹X) exceeds available balance (₹Y)"`.
   - **Status & Historical Expiry Validation:**
     - For any net increase (`desiredPaise > confirmedByThisBOE + pendingByThisBOE`), determine `referenceDate`: linked `boe_details.be_date` when `boeID != ""`, or `today` when unlinked.
     - Allow `status == 'ACTIVE'` or `status == 'EXPIRED'` **only if** `expiry_date >= referenceDate` (so historical/backfilled BOEs can use scrips valid on the BOE filing date). Block `SUSPENDED` scrips (or `EXHAUSTED` scrips when a net increase is requested).
     - When `desiredPaise <= confirmedByThisBOE + pendingByThisBOE` (re-saving/reducing an already-allocated or exhausted scrip on the same BOE), do not block due to `EXHAUSTED` or `EXPIRED` status.
4. **Per-Part Overrun Block:** Block save if `result.HasBlockingRoDTEPOverrun` is true.

#### B. Drawer Coexistence & Ownership (`RoDTEPAllocationDrawer` vs `BOEEntryPage`)
- Add a lightweight migration (`0031_rodtep_calc_source.sql`) adding `source TEXT NOT NULL DEFAULT 'MANUAL_DRAWER' CHECK (source IN ('MANUAL_DRAWER', 'BOE_CALCULATION'))` to `rodtep_allocations` (and `calc_id TEXT` optional reference) plus `managed_by_calculation INTEGER` / derived flag on `BOEEvalContext` (`ManagedByCalculation bool`, `CalculationID string`).
- When a linked BOE has an active `boe_calculations` record with `len(rodtepEntries) > 0`:
  - `SaveCalculation` owns and synchronizes `BOE_CALCULATION` allocations for that `boeId` (if the user removes all `rodtepEntries` in `BOEEntryPage`, `SaveCalculation` releases/reverses `BOE_CALCULATION` rows for that `boeId` while leaving any unrelated `MANUAL_DRAWER` BOEs untouched).
  - `RoDTEPAllocationDrawer` displays those allocations and ledger history in **read-only mode** with a clear banner: *"RoDTEP scrip debits for this BOE are managed by the BOE Duty Calculation Engine"*, and backend `AllocateScrips` / `ConfirmActualDebit` / `CloseAllocation` reject manual mutations for a BOE whose debits are calculation-managed.
- BOEs without `rodtepEntries` in `boe_calculations` remain fully editable in `RoDTEPAllocationDrawer` as before.

#### C. Automatic Ledger Synchronization (Inside `SaveCalculation` Tx when `boeID != ""`)
Determine `finalizeConfirmed` from the linked `boe_details` row + `reconStatus`:
- `finalizeConfirmed = true` when `be_number != ""` AND (`reconStatus == "Reconciled"` OR `boe_stage == "FINAL_COPY"` OR `ooc_date != ""` OR `challan_number != ""` OR `duty_paid > 0`).
- `supportingDocRef = "BOE-" + beNumber` (and `challanNumber = boe.ChallanNumber`, `debitDate = firstNonEmpty(boe.PaymentDate, boe.OOCDate, boe.BEDate, today)`).

For the union of all `scripID`s in `{existing BOE_CALCULATION allocations/ledger for this boeID}` ∪ `{desiredPaise}` (sorted deterministically):
1. Let `desired = desiredPaise[scripID]` (0 if removed).
2. Let `confirmedNet = confirmedByThisBOE[scripID]` and `pendingList = openAllocations(boeID, scripID)`.
3. **Case 1: `desired < confirmedNet`** (user reduced or removed a previously confirmed scrip debit):
   - First release all unconfirmed `pendingList` allocations (reduce `pending_allocated_paise`, set `released_amount_paise`, status `CANCELLED`/`CLOSED`).
   - Record an append-only `DEBIT_REVERSAL` row in `rodtep_debit_ledger` for `excess = confirmedNet - desired` (referencing the latest `DEBIT_CONFIRMED` row for `(boeID, scripID)`, re-crediting `confirmed_balance_paise` and `reversal_recredit_paise`, restoring `status = 'ACTIVE'` if `expiry_date >= today`, else `'EXPIRED'`).
4. **Case 2: `desired >= confirmedNet`**:
   - Let `neededFromPendingOrNew = desired - confirmedNet`.
   - Reconcile `pendingList` total (`currentPending`) against `neededFromPendingOrNew`:
     - If `currentPending > neededFromPendingOrNew`: release the excess from open allocations (`pending_allocated_paise -= excess`, update `released_amount_paise` and allocation `status`).
     - If `currentPending < neededFromPendingOrNew`: reserve the delta `addReserve = neededFromPendingOrNew - currentPending` (creating a new `rodtep_allocations` row with `source = 'BOE_CALCULATION'` and part breakdown in `remarks`, incrementing `pending_allocated_paise`).
   - If `finalizeConfirmed` is true and `neededFromPendingOrNew > 0`:
     - Confirm all open allocations up to `neededFromPendingOrNew` into `rodtep_debit_ledger` (`DEBIT_CONFIRMED`, `supporting_doc_ref = supportingDocRef`, `challan_number = challanNumber`), decrementing `confirmed_balance_paise` and `pending_allocated_paise`, incrementing `confirmed_utilized_paise`, setting allocation status to `CONFIRMED`, and marking scrip `EXHAUSTED` if `confirmed_balance_paise == 0`.
5. Write corresponding `rodtep_audit_logs` entries for every reservation, release, confirmation, or reversal.

#### D. Unlinking, Switching BOE, Deleting, and Cross-Flow Promotion
1. **Switching or Clearing `boeId` in `SaveCalculation`:**
   - Read the previously persisted `boe_id` on `boe_calculations` (if updating an existing calculation). If `prevBoeID != ""` and `prevBoeID != newBoeID`, automatically release/reverse all calculation-synced RoDTEP allocations/debits on `prevBoeID` inside the same transaction before syncing `newBoeID` (if `newBoeID != ""`).
2. **`shipment_wizard.Service.UnlinkBOE` & `boe_summary.Service.Delete` (and Recycle Bin Restore):**
   - When `UnlinkBOE` clears `boe_calculations.boe_id` or `boe_summary.Delete` soft-deletes a `boe_calculations` row, automatically release pending `BOE_CALCULATION` allocations and post `DEBIT_REVERSAL` rows for any confirmed debits tied to that calculation's `boe_id` inside the same transaction.
   - If a soft-deleted calculation is later restored from Recycle Bin (`recycle_bin` restore) with `boe_id != ""` and `len(rodtepEntries) > 0`, re-run `SyncBOEDebitEntries` (failing restore cleanly if scrip balance is no longer available).
3. **Finalizing / Linking Outside `BOEEntryPage` (`shipment_wizard` & `boe.Service.Update`):**
   - Inject the shared RoDTEP sync helper into `shipment_wizard.Service` and `boe.Service` in `bootstrap.go`.
   - Whenever `SaveStepBOEFirstCopy`, `SaveStepDutyPayment` (when auto-linking `boe_calculations.boe_id`), `SaveStepBOEFinalCopy`, or `boe.Service.Update` links a calculation or promotes a linked BOE to `FINAL_COPY` / `OOC` / Challan Paid, check for an active `boe_calculations` record with `len(rodtepEntries) > 0` and call `SyncBOEDebitEntries` inside the transaction so pending `ALLOCATED` reservations are automatically confirmed into `rodtep_debit_ledger`.

#### E. Unlinked Calculation (`boeID == ""`) & Preview Endpoint
- If `boeID == ""`, `SaveCalculation` persists `rodtepEntries` in `form_values_json` and still runs the scrip existence + balance check against live `rodtep_scrips` so invalid entries cannot be saved, while skipping `rodtep_allocations` writes until a BOE Registry record is linked.
- Update `PreviewCalculation` on `boe_entry.Service` to run the same scrip-balance check when `db != nil` so the UI immediately sees both server-verified per-part and per-scrip validation flags.

---

### 3.4 ICEGATE BOE PDF Parser & AI Fallback

1. **Deterministic Parser (`backend/services/boe_entry/icegate_parser.go`):**
   - Add `parseLicenceDetails(lines []string, doc *models.ParsedBOEDocument)`:
     - Enter section when a line contains `LICENCE DETAILS` (case-insensitive) or header columns `1.INVSNO` + `4.LIC NO` + `11.DEBIT DUTY`.
     - Continue across page breaks (skipping chrome lines via `isBOEPageChrome` and repeated column headers) until hitting a subsequent Part/Section header (`PART -`, `DECLARATION`, `G. `, `VERIFY USING`).
     - Match data rows with flexible regex supporting optional `10.UQC`:
       - `^(\d{1,3})\s+(\d{1,3})\s+(\d{1,3})\s+([A-Z0-9]{6,20})\s+(\d{2}[-/](?:[A-Z]{3}|\d{2})[-/]\d{2,4})\s+([A-Z]{2,6})\s+(IN[A-Z0-9]{4})\s+([0-9][0-9,]*(?:\.\d+)?)\s+([0-9][0-9,]*(?:\.\d+)?)(?:\s+([A-Z]{2,5}))?\s+([0-9][0-9,]*(?:\.\d+)?)\s*$`
     - Normalize `LicDate` via `normalizeBOEDate`.
     - Append parsed rows to `doc.RoDTEPDebits`.
     - For rows where `strings.EqualFold(schemeCode, "RD")` (RoDTEP): locate the matching item `(InvoiceSrNo, ItemSrNo)` in `invMap` and, if its `CalculationMethod` is still `"Standard"` (not `"CEPA"`), set `CalculationMethod = "Rodtep"`.
   - Also check Part III notifications/schemes: if a line in Part III has `Notn No.` / `Scheme` indicating RoDTEP (e.g. `RODTEP`), mark `CalculationMethod = "Rodtep"` if not `CEPA`.

2. **AI Fallback (`backend/services/ai/service.go`):**
   - Extend `ExtractBOECalculation` JSON schema & system prompt with:
     - `"rodtepDebits":[{"invoiceSrNo":number,"itemSrNo":number,"licSrNo":number,"licNo":string,"licDate":"YYYY-MM-DD","schemeCode":string,"portCode":string,"debitValueInr":number,"quantity":number,"unit":string,"debitDutyInr":number}]`
     - Instruct the model to extract `F. LICENCE DETAILS` rows (especially `CODE = RD`) and set `calculationMethod: "Rodtep"` for items covered by RoDTEP scrips.

---

### 3.5 Frontend UX (`BOEEntryPage.tsx`, `UploadBoeDialog.tsx`, `ViewReconciledBoeDialog.tsx`, `boe-export.ts`)

1. **`BOEEntryPage.tsx` (BOE Duty Calculation Engine):**
   - Load all non-deleted scrips (`rodtepService.listScrips('ALL', 'ALL', '')`, filtering *new* selection options to `ACTIVE` scrips with balance or valid historical expiry, while keeping any scrip already referenced by `params.rodtepEntries`—even if `EXHAUSTED` or `EXPIRED`—selectable/visible in existing rows) and, when `params.boeId` is set, `rodtepService.getBOEEvalContext(params.boeId)` so edit-safe available balances per scrip are known live in the UI.
   - Replace the single `ICEGATE RoDTEP E-Scrip Balance (INR)` numeric box with a dedicated **RoDTEP Electronic Scrip Debit Details** card (styled analogously to the blue **CEPA** card, using emerald/teal accents):
     - Header shows summary badges: total debited INR, scrip count, and validation status (`Balanced`, `Unlinked BOE (syncs on link)`, or warning/blocker badge).
     - **"+ Add Scrip Debit"** button adds a row; if no entries exist yet and any item has `calculationMethod === 'Rodtep'`, show the card prominently with a quick prompt to add scrip debit rows.
     - **Entry Table Columns:**
       1. **RoDTEP Scrip No. (Master Select):** Searchable/filterable `<Select>` listing active scrips (`<scripNumber> · <portCode> · Avail: ₹<amount>`). No free-text entry.
       2. **Part No. (Line Item Select):** `<Select>` listing current shipment line items (`<partNumber> — <description> (Gross BCD: ₹<grossBcd>)`), binding `itemId` + `partNumber`.
       3. **Debit Value (INR):** Optional numeric input (`8.DEBIT VALUE`).
       4. **Debited Duty (INR) *:** Numeric input (`11.DEBIT DUTY`), triggers `recompute(...)` and auto-sets the matched line item's `calculationMethod` to `'Rodtep'`.
       5. **Status / Remove:** Inline per-row indicator (remaining scrip balance / overrun warning) + delete button.
     - **Summary Footer inside Card:**
       - Per-scrip usage chips (`Scrip 2504034151: ₹3,389 / Avail ₹50,000`).
       - Per-part coverage summary (`Part 53130471: ₹260,842.50 / Gross BCD ₹260,842.50`).
   - **Save Blockers in `BOEEntryPage.tsx`:**
     - Display destructive alert banners when `result.hasBlockingRodtepOverrun` is true or any scrip exceeds its available balance, and disable **Save Calculation** until resolved.
   - **Legacy Read-Only Fallback:** If opening an old calculation that has `rodtepScripBalance > 0` and empty `rodtepEntries`, show a small notice explaining it uses legacy aggregate balance until scrip rows are added.

2. **`UploadBoeDialog.tsx` (Upload BOE PDF & Update Calculation):**
   - Load all scrips from `rodtepService.listScrips('ALL', 'ALL', '')` when the dialog opens (or on parse).
   - Filter `parsedDoc.rodtepDebits` for the selected invoice (`invSNo === selectedInvoice.invoiceSrNo`, or all if single invoice) where `schemeCode === 'RD'` (or empty/RoDTEP).
   - Map each `(invoiceSrNo, itemSrNo)` to the matched `BOECalculationItemInput` using `itemMatches` (`m.parsedItem?.itemSrNo === d.itemSrNo`).
   - Match each `d.licNo` (trimmed, case-insensitive) against `rodtep_scrips`:
     - **Matched & Active with sufficient balance:** Green badge + shows available INR.
     - **Matched & Insufficient / Inactive / Expired:** Amber/Red badge showing available vs required INR.
     - **Not found in RoDTEP Scrips Master:** Red badge `"Not in RoDTEP Master"` with alert banner listing missing scrip numbers and a note to register them in **RoDTEP Scrips** first.
   - Show an **Extracted RoDTEP Scrip Debits** preview table inside `UploadBoeDialog` with counts (e.g., `17 debit rows across 14 scrips`).
   - On **Apply to Calculator**:
     - Populate `next.rodtepEntries` with all matched entries (preserving `scripId`, `scripNumber`, `scripPortCode`, `licDate`, `itemId`, `partNumber`, `debitValueInr`, `debitAmountInr`).
     - Update `next.rodtepScripBalance` to the total matched debit amount.
     - Auto-set matched line items' `calculationMethod = 'Rodtep'` (unless `CEPA` takes precedence without RoDTEP debit).
     - If any extracted scrip was missing from `rodtep_scrips`, warn via `toast.warning(...)` so the user knows unmatched scrips were omitted; disable **Apply & Save Calculation** if any extracted scrip is missing or exceeds available balance (while still allowing **Apply to Calculator** to inspect/edit).

3. **`ViewReconciledBoeDialog.tsx`, `EditReconciledBoeDialog.tsx` & `boe-export.ts`:**
   - Render a **RoDTEP Electronic Scrip Debits** table in `ViewReconciledBoeDialog.tsx` when `detail.params.rodtepEntries?.length` > 0 (Scrip No., Port, Lic Date, Part No., Debit Value, Debited Duty INR).
   - In `EditReconciledBoeDialog.tsx`, when `detail.params.rodtepEntries?.length` > 0, replace the legacy flat `rodtepScripBalance` input with a read-only summary of the active scrip debits and direct users to **"Open Full Calculator"** to edit scrip-part entries (preserving `rodtepEntries` on save and preventing a silent no-op).
   - Add a **`RoDTEP Scrips`** worksheet to `exportBOEExcel` and an autotable section to `exportBOEPdf` when `params.rodtepEntries?.length` > 0.

---

## 4. Builder Calls Summary (For Review)

- **Container-split part mapping:** When `UploadBoeDialog` matches multiple split `LineItems` for the same part number to one consolidated `F. LICENCE DETAILS` row, `DebitDutyINR` is prorated across split lines by `GrossBCD` (with rounding remainder on the last line) rather than duplicating or failing the per-part cap.
- **Scrip dropdown visibility on edits:** `BOEEntryPage` fetches all non-deleted scrips so `EXHAUSTED`/`EXPIRED` scrips already attached to a saved BOE continue to render and remain editable, while restricting *new* additions to valid scrips.
- **`EditReconciledBoeDialog.tsx`:** Shows a read-only RoDTEP scrip summary + link to Full Calculator when `rodtepEntries` exist instead of duplicating the full multi-row scrip editor inside the quick-edit modal.

---

## 5. Verification Plan

1. **Go Unit Tests:**
   - `backend/pkg/finance/customs/duty/duty_test.go`: Multi-scrip on one part, one scrip split across multiple parts, per-part overrun blocking, SWS/IGST invariance on Gross BCD, backward compatibility with legacy `RoDTEPScripBalance`.
   - `backend/services/boe_entry/icegate_parser_test.go`: Real `F. LICENCE DETAILS` fixture matching the provided ICEGATE screenshot (17 rows across 2 items, shared scrip numbers, missing `UQC` column, 2-decimal `DEBIT DUTY`).
   - `backend/services/boe_entry/calculator_test.go` & new ledger sync tests: `SaveCalculation` auto-allocating `rodtep_allocations`, auto-confirming `rodtep_debit_ledger` for `FINAL_COPY`/`OOC`, idempotent re-save, edit reduction triggering `DEBIT_REVERSAL`, scrip-balance overrun blocking, and rejection of unregistered scrips.
2. **Frontend Tests:**
   - `frontend/src/pages/BOE.test.tsx`: Rendering RoDTEP scrip-part entry table, selecting master scrips & part numbers, live balance/overrun validation, `UploadBoeDialog` extracting `F. LICENCE DETAILS` and flagging missing master scrips.
3. **Full Checks:**
   - Regenerate Wails bindings (`wails3 generate bindings -ts ./...`), `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./...`, `npm run type-check`, `npm test`, `npm run build`.

---

## 6. Review Findings & Implementation Notes (2026-12-12)

The design was implemented with the following corrections found during code review against the live codebase.

### 6.1 Corrections to the design
1. **`itemId` is not a line key.** `BOECalculationItemInput.ItemID` is the Item Master id, so container-split rows of one part share it. Entries are therefore matched **by normalized part number** (fallback: `itemId` → part), and the engine itself prorates a part's total debit across that part's rows by Gross BCD (paise-exact, remainder on the last row). `UploadBoeDialog` no longer needs its own proration (§3.2 "Builder Call" / §4 first bullet are superseded). The per-part cap is checked against the combined Gross BCD of the part's rows.
2. **CEPA keeps precedence.** A debited `Standard` line becomes `Rodtep`; a `CEPA` line is never switched (switching would replace a 0% preferential BCD with the tariff rate through the `BOEBCDRate == 0` fallback). A debit on a zero-BCD CEPA part is reported as a per-part overrun.
3. **Rounding.** ICEGATE debits are 2-decimal while item Gross BCD is 1-decimal. In entry mode line `BCDCashPayable` is `round2(grossBCD − debit)` and any residual ≤ ₹0.05 is treated as fully covered (no phantom ₹0.02 cash BCD). Header `BCDCashTotal = roundWhole(Σ line cash BCD)`. Legacy mode is byte-for-byte unchanged.
4. **Reversals must be split across debits.** §3.3 C Case 1 reversed against "the latest DEBIT_CONFIRMED row"; `trg_validate_reversal_limits` caps each reversal at that row's unreversed amount, so a reduction spanning two confirmations (e.g. First Copy then Final) would abort. Reversals are now applied LIFO across all calculation-owned confirmed debits.
5. **One idempotent reconciler instead of per-flow cases.** `backend/services/rodtep/calcsync.SyncBOETx(tx, boeID, operator, reason)` derives the desired state from *the active calculation linked to the BOE* (zero when unlinked, deleted, switched, or the BOE is soft-deleted) and applies only the difference (reserve / release / confirm / append-only reversal). Every flow calls it inside its own transaction: `SaveCalculation` (previous BOE then current BOE), `PreviewCalculation` (read-only `CheckEntries`), shipment wizard `SaveStepBOEFirstCopy` / `UnlinkBOE` / `SaveStepDutyPayment` / `SaveStepBOEFinalCopy`, `boe.Service.Update` (now transactional), `boe_summary.Service.Delete` (now transactional), and Recycle Bin restore (single and cascade) of `boe_calculations` / `boe_details`.
6. **Ownership is scoped by `source`.** Held/confirmed amounts only count `BOE_CALCULATION` rows (reversals carry the original `allocation_id`; drawer reversals of calc-owned debits are also recognised via `reversal_of_id`). If a BOE already holds **manual drawer** reservations or net confirmed debits, saving scrip entries is blocked with a clear message instead of silently adopting or reversing them. Migration 0031 also adds `calc_id` and a trigger that makes `source` immutable.
7. **Drawer guards include `ReverseDebit`.** `AllocateScrips` (calc-managed BOE), `ConfirmActualDebit`, `CloseAllocation` and `ReverseDebit` (calc-owned allocation / debit) are rejected. `BOEEvalContext` gains `managedByCalculation` + `calculationId`; allocations expose `source` / `calcId`; the drawer shows a read-only banner and a "BOE Calc" badge.
8. **Edit-safe balances come from the server.** `BOECalculationResult.rodtepScripChecks[]` (debited, edit-safe available, held-by-this-BOE, blocking message) is returned by Preview/Save, so the UI never re-derives held amounts. When a saved calculation is unlinked or switched, the pre-check counts what it holds on its *previous* BOE (released in the same transaction).
9. **Licence parser termination.** `VERIFY USING …` is page chrome (footer), not a section end; terminating on it would cut multi-page tables. A repeated banner of the *same* PART on a new page continues the section; a different PART, the next lettered section (`G. …`) or `DECLARATION` ends it. QTY and UQC are both optional.
10. **Bool flags are `omitempty`.** `hasBlockingRodtepOverrun`, allocation `source` and `managedByCalculation` are `omitempty` so regenerated TS bindings make them optional and existing typed fixtures keep compiling.

### 6.2 Known limitations / follow-ups
- **AI fallback + privacy redaction:** with *Redact sensitive data* enabled, `RedactSensitiveText` masks every 10+ digit number in the prompt text, including RoDTEP LIC NOs (and challan numbers). Redacted licence rows are dropped with a parser warning. Consider `RedactLogisticsPII` for BOE extraction. Scanned-image input is unaffected. `maxTokens` for BOE extraction was raised 4096 → 8192 for long licence tables.
- **Unlinked calculations do not reserve.** Two unlinked calculations can both pass the advisory balance check; the authoritative check runs when the BOE is linked (save or wizard step) and fails that transaction cleanly.
- **Scrip port vs BOE port** is not validated (same as the existing drawer). A non-blocking warning could be added to `CheckEntries` if port-of-registration usage must be enforced.
- **Confirmation evidence** uses `supporting_doc_ref = "BOE-<beNumber>"` (no ICEGATE transaction ref), satisfying the ledger CHECK without touching the partial unique index.
- **Wails bindings** in `frontend/bindings/.../models.ts` were hand-edited to match; regenerate with `wails3 generate bindings -ts ./...` on the build machine.

### 6.3 Verification performed
- Go (go1.24 toolchain against the repo's packages, tags `json1,sqlite_fts5,sqlite_foreign_keys`): all `./backend/...` packages, including new tests `duty/rodtep_entries_test.go`, `rodtep/calcsync/calcsync_test.go`, `boe_entry/icegate_licence_test.go`, `boe_entry/rodtep_save_test.go`; migration-count assertions updated to 31.
- Frontend: `tsc --noEmit`, `vitest run` (48 files / 280 tests incl. `lib/boe-rodtep.test.ts`, `RoDTEPScripDebitCard.test.tsx`, `UploadBoeDialog.rodtep.test.tsx`), `vite build`.
- Still to run on the Windows build machine: `wails3 generate bindings`, `go test` with the project's Go 1.26 toolchain, and a manual check against a real ICEGATE BOE PDF with F. LICENCE DETAILS.
