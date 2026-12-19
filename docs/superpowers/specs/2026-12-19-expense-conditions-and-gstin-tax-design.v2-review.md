# Design: Expense Condition Rules & Service Provider GSTIN Tax Resolution

**Date:** 2026-12-19
**Status:** Draft v2 — reviewed 2026-12-19 (revisions tagged **[R1]–[R10]**, see §7 Review Log); pending user approval

---

## 1. Intent & Why

Import shipments incur different mandatory and conditional local/freight charges depending on **Shipment Mode** (`Sea`, `Air`, `Road`, `Rail`, `Courier`), **Shipment Type** (`LCL`, `FCL`, `Air Cargo`, `Courier`, `Breakbulk`), and **Incoterm** (`CIF`, `EXW`, `FOB`, `CFR`, etc.).

Today:
1. `expense_types` is a flat catalog with default GST/TDS rates and no linkage to shipment mode, shipment type, or incoterm.
2. When entering expense bills (Single Invoice, Multi-Provider Batch, or Shipment Wizard Step 6), operators must manually remember and select every applicable expense head.
3. Neither the Expenses module nor the Shipment Wizard checks whether required expenses for a shipment's mode/type/incoterm have been recorded before freezing.
4. Service Provider GST treatment (`CGST + SGST` vs `IGST` based on Provider GSTIN vs Company GSTIN) is only partially wired: `ExpensesPage` calls `detectSupplyType`, while `StepExpensesPanel` in `StepDeliveryExpensesFreezePanels.tsx` hardcodes `'unknown'`, `ImportBulkCSV` ignores provider GSTIN supply type when applying defaults, and `ManageServiceProvidersDialog` does not auto-derive state from GSTIN or display/configure provider GST defaults.

### Concrete Example From Requirements
- For an **LCL** shipment under **CIF**, the shipment must expect:
  - `Transport Charges-LCL`
  - `Clearing & Forwarding LCL`
  - `LCL Charges`
  - `Warehouse Charges-LCL`
- When the shipment is **EXW** (e.g., `Sea` / `LCL` + `EXW`), it must **add**:
  - `Freight & Transport - Import SEA`
- The condition setup must be configurable across **all modes** (e.g., `Sea`, `Air`, `Road`, `Rail`, `Courier`) and **all shipment types / incoterms**.

---

## 2. Goals, Non-Goals, and Anti-Goals

### Goals
1. **Configurable Condition Rules for All Modes:** Add a CRUD-managed `expense_condition_rules` catalog in the Expenses module supporting `Shipment Mode`, `Shipment Type`, and `Incoterm` (each supporting `*` / All or specific lookup values), mapped to an `ExpenseType`, optional `Default Service Provider`, `Required` vs `Optional`, and `Sort Order`.
2. **Additive Rule Matching:** Evaluate all active rules matching a shipment (`mode` matches `*` or `shipment.shipmentMode`, `type` matches `*` or `shipment.shipmentType`, `incoterm` matches `*` or `shipment.incoterm`) and merge/deduplicate by `expenseTypeId` so incoterm-specific charges (like `EXW` freight) cleanly layer on top of mode/type base charges.
3. **Auto-Populate Suggested Expense Lines:** When entering bills for a shipment (Single Invoice, Multi-Provider Batch, and Shipment Wizard Step 6), automatically populate unbilled matching expense lines (and allow one-click reload/reset of remaining expected items).
4. **Missing-Expenses Checklist & Freeze Warning:** Show a live checklist of expected vs recorded vs missing expenses on the Shipment Expenses view, Shipment Detail, Shipment Wizard Step 6, and **Shipment Wizard Step 7 (`FreezeReadinessReport`)** + **ShipmentsPage Freeze action**—**warning and requiring confirmation/override** (not hard-blocking freeze). **[R3]** Any expected expense can also be marked **Not Applicable / Waived** for a shipment (reason required), so a known exception stops warning at every freeze.
5. **Service Provider GSTIN-Driven CGST / SGST / IGST:**
   - Auto-derive Indian state from the 2-digit GSTIN prefix in the Service Provider UI.
   - Store provider GST treatment (`gst_treatment`: `AUTO` | `UNREGISTERED` | `EXEMPT` | `OVERSEAS` | `RCM`) on `service_providers`. **[R6]** `default_gst_rate_bp` is dropped from v1: the GST *rate* always comes from the `ExpenseType`; the provider only decides *which* tax heads apply (CGST+SGST vs IGST vs none).
   - Unify supply-type resolution (`intra` → `CGST + SGST`, `inter` → `IGST`, `unregistered/exempt/overseas/rcm` → `0%` on the bill) across `ExpensesPage` (Single + Batch), `StepExpensesPanel`, `Paste Lines`, and `ImportBulkCSV`, using **one canonical Go resolver** plus a TS mirror checked against shared test cases **[R7]**.

### Non-Goals
- Hard-blocking shipment freeze when expected expenses are missing.
- Auto-creating zero-amount or placeholder `expense_invoices` in the database without user entry.
- Replacing `tally_expense_type_mappings` (Tally ledger mapping stays separate and unchanged).
- Overwriting already-saved `expense_invoices` or user-entered manual GST lines during edits.
- Posting RCM liability / ITC entries. The `RCM` / `OVERSEAS` treatments only zero-rate the bill line and show a badge; liability accounting stays in Tally.
- Exclusion rules ("for DDP, remove X"). v1 rules are additive only; per-shipment exceptions use Waive **[R3]**.

### Anti-Goals
- Duplicating shared base charges across every `(Mode × Type × Incoterm)` combination.
- Breaking existing SQLCipher migration invariants, `ParentChildRegistry` delete protection, or whole-rupee integer-paise math.

---

## 3. Approaches Considered

1. **Approach 1 — Additive Condition Rules Engine (Selected):**
   - Separate `expense_condition_rules` table + dedicated **Expense Conditions** tab/dialog in Expenses module; rules evaluate additively on `(shipmentMode, shipmentType, incoterm)`.
   - *Trade-off:* Adds one new table and UI tab, but keeps `expense_types` focused on tax defaults and avoids duplicating mode charges across every incoterm.
2. **Approach 2 — Condition Tags on `expense_types`:**
   - Add mode/type/incoterm columns directly on `expense_types`.
   - *Trade-off:* Fewer tables, but cannot model per-mode requirement levels, ordering, or default providers without cluttering `ManageExpenseTypesDialog`.
3. **Approach 3 — Static Per-Combination Templates:**
   - Named templates per `(Mode, Type, Incoterm)`.
   - *Trade-off:* Forces duplicating shared LCL charges across CIF, EXW, FOB, CFR, etc.

---

## 4. Detailed Architecture & Design

### 4.1 Database Schema (Migration `0035_expense_condition_rules_and_provider_gst.sql`)

1. **New table `expense_condition_rules`:**
   - `id TEXT PRIMARY KEY` (prefix `ECR-`)
   - `rule_name TEXT NOT NULL DEFAULT ''` (optional descriptive label; auto-generated display fallback from criteria if empty)
   - `shipment_mode TEXT NOT NULL DEFAULT '*' COLLATE NOCASE` (`*` or lookup value e.g. `Sea`, `Air`, `Road`, `Rail`, `Courier`)
   - `shipment_type TEXT NOT NULL DEFAULT '*' COLLATE NOCASE` (`*` or lookup value e.g. `LCL`, `FCL`, `Air Cargo`, `Courier`, `Breakbulk`)
   - `incoterm TEXT NOT NULL DEFAULT '*' COLLATE NOCASE` (`*` or lookup value e.g. `CIF`, `EXW`, `FOB`, `CFR`, `DAP`, `DDP`, `FCA`, `CPT`, `CIP`)
   - **[R1]** The wildcard is stored only as `*`. The service turns `''` into `*` on write; add `CHECK (shipment_mode <> '' AND shipment_type <> '' AND incoterm <> '')`. (`tally_expense_type_mappings` uses `''` as its wildcard; do not copy that convention here.)
   - **[R1]** Values are stored in canonical form: mode/type = the `options` `value` (`Sea`, `LCL`, …); incoterm = upper-case 3-letter code.
   - `expense_type_id TEXT NOT NULL REFERENCES expense_types(id)`
   - `default_service_provider_id TEXT REFERENCES service_providers(id)` (nullable)
   - `is_required INTEGER NOT NULL DEFAULT 1 CHECK (is_required IN (0, 1))`
   - `sort_order INTEGER NOT NULL DEFAULT 100`
   - `is_active INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1))`
   - `remarks TEXT NOT NULL DEFAULT ''`
   - `created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))`
   - `updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))`
   - `deleted_at TEXT`
   - `deleted_by TEXT`
   - Unique active index: `CREATE UNIQUE INDEX IF NOT EXISTS idx_ecr_active_unique ON expense_condition_rules(shipment_mode, shipment_type, incoterm, expense_type_id) WHERE deleted_at IS NULL;`
   - Lookup index: `CREATE INDEX IF NOT EXISTS idx_ecr_lookup ON expense_condition_rules(is_active, deleted_at, sort_order);`

1b. **New table `shipment_expense_waivers` [R3]:**
   - `id TEXT PRIMARY KEY` (prefix `SEW-`), `shipment_id TEXT NOT NULL REFERENCES shipments(id)`, `expense_type_id TEXT NOT NULL REFERENCES expense_types(id)`, `reason TEXT NOT NULL`, `waived_by TEXT NOT NULL`, `created_at`, `deleted_at`, `deleted_by`.
   - `CREATE UNIQUE INDEX IF NOT EXISTS idx_sew_active ON shipment_expense_waivers(shipment_id, expense_type_id) WHERE deleted_at IS NULL;`
   - A waived item has checklist status `WAIVED`. It counts as satisfied and never triggers the freeze warning. Waive and un-waive are refused once the shipment is frozen.
   - Register under `shipments` and `expense_types` in `ParentChildRegistry`.

2. **Alter `service_providers`:**
   - `ALTER TABLE service_providers ADD COLUMN gst_treatment TEXT NOT NULL DEFAULT 'AUTO' CHECK (gst_treatment IN ('AUTO','UNREGISTERED','EXEMPT','OVERSEAS','RCM'));`
   - ~~`default_gst_rate_bp`~~ **removed [R6].** Many heads are legitimately 0%, for example pure-agent reimbursements such as CFS or port charges paid on the importer's behalf. A provider-level fallback rate would silently add GST to them.
   - **[R6] Backfill:** `UPDATE service_providers SET state = CASE substr(gstin,1,2) WHEN '33' THEN 'Tamil Nadu' WHEN '29' THEN 'Karnataka' … END WHERE (state IS NULL OR trim(state) = '') AND length(gstin) = 15;` (full 01–38/97/99 map), so existing providers resolve without manual edits.
   - Semantics:
     - `AUTO` (default): Compare Provider GSTIN (first 2 digits) against active Company GSTIN (first 2 digits), falling back to state name comparison. Same → `intra` (`CGST + SGST`); different → `inter` (`IGST`). If neither GSTIN nor state resolves, keep `unknown` (ExpenseType defaults as-is).
     - `UNREGISTERED`, `EXEMPT`: Force `0%` CGST / SGST / IGST on Auto lines (the user can still override per line).
     - `OVERSEAS` (foreign forwarder or agent with no GSTIN, common for EXW freight): `0%` on the bill line, with the badge "Import of service — IGST under RCM".
     - `RCM` (e.g. GTA road transport under reverse charge): `0%` on the bill line, with the badge "RCM applicable".
     - **[R6]** In `AUTO`, a provider with **no GSTIN and no state** stays `unknown`, *and* the UI shows the amber hint "Provider GSTIN missing — check tax heads". It must not silently fall back to `ExpenseType` defaults without a warning.
     - **[R6]** If the user types a State that conflicts with the GSTIN prefix, the GSTIN wins and the form shows a warning.

3. **Delete Protection & Migration Audit Updates:**
   - Register `{ChildTable: "expense_condition_rules", FKColumn: "expense_type_id"}` under `"expense_types"` and `{ChildTable: "expense_condition_rules", FKColumn: "default_service_provider_id"}` under `"service_providers"` in `backend/database/integrity/dependency_guard.go` (`ParentChildRegistry`).
   - Add matching `BEFORE DELETE` protection triggers on `expense_types` / `service_providers` if needed for physical deletes, following `0013_foreign_key_delete_protection.sql`.
   - Update `backend/database/migrations/migrations_audit_test.go` (`CurrentVersion` = `35`, table count = `191`: `expense_condition_rules` + `shipment_expense_waivers` **[R3]**).
   - **Seeding safety:** Do *not* unconditionally insert dummy `expense_types` or `expense_condition_rules` inside migration `0035` in a way that breaks existing Go/Vitest tests expecting empty catalogs on fresh DBs. Instead, provide an explicit **"Seed Standard Rules / Preset"** RPC + UI action (`SeedDefaultExpenseConditionRules`) that idempotently creates missing standard `ExpenseType` entries (e.g. `Transport Charges-LCL`, `Clearing & Forwarding LCL`, `LCL Charges`, `Warehouse Charges-LCL`, `Freight & Transport - Import SEA`, plus FCL/Air equivalents) and links them to condition rules on user request, while keeping `expense_condition_rules` CRUD available from an empty state too. **[R8]** The seed action first opens a **preview dialog**. It lists the rules to be created and which `ExpenseType` names already exist, matched case-insensitively and ignoring spaces/hyphens (so `Transport Charges-LCL` matches `Transport Charges - LCL`). It also lists which types would be new, and the user ticks what to create. Never create a near-duplicate expense type: each type also carries its own Tally ledger mapping.

### 4.2 Backend Models & Services (`backend/models/expense.go`, `backend/services/expenses/`, `backend/services/shipment_wizard/`)

1. **Models (`backend/models/expense.go`):**
   - Extend `ServiceProvider` and `ServiceProviderInput` with `GSTTreatment string` (`gstTreatment`) and `DefaultGSTRateBP int64` (`defaultGstRateBp`).
   - Add:
     - `ExpenseConditionRule` & `ExpenseConditionRuleInput`
     - `ShipmentExpenseChecklistItem` (`ruleId`, `ruleName`, `expenseTypeId`, `expenseTypeName`, `defaultServiceProviderId`, `defaultServiceProviderName`, `isRequired`, `sortOrder`, `matchedCriteria`, `status`: `"RECORDED"` | `"MISSING"` | `"WAIVED"` **[R3]**, `waiveReason`, `recordedAmountPaise`, `recordedInvoiceCount`, `defaultCgstRateBp`, `defaultSgstRateBp`, `defaultIgstRateBp`, `defaultTdsRateBp`)
     - `ShipmentExpenseChecklist` (`shipmentId`, `shipmentMode`, `shipmentType`, `incoterm`, `items`, `requiredTotal`, `requiredRecorded`, `requiredMissing`, `optionalTotal`, `optionalMissing`, `missingRequiredNames`, `isComplete`, `criteriaWarnings` **[R1]**, e.g. "Shipment Type is blank — LCL/FCL rules cannot be evaluated")
   - Update `backend/models/shipment_wizard.go`:
     - Add `ExpenseChecklist *models.ShipmentExpenseChecklist` (`expenseChecklist,omitempty`) to `ShipmentWizardState` and `FreezeReadinessReport` **and** a flat `MissingRequiredExpenses []string` on `FreezeReadinessReport` (decided **[R4]**: both, not either), so Step 6 and Step 7 always carry live checklist status and the freeze dialog needs no second call.

2. **Rule Matching & Additive Merge (`backend/services/expenses/conditions.go`):**
   - `MatchesCondition(rule, shipmentMode, shipmentType, incoterm) bool`:
     - Each criterion matches case-insensitively when `ruleVal == "" || ruleVal == "*"` OR `strings.EqualFold(ruleVal, shipmentVal)`.
     - **[R1] Normalize before matching.** Use one helper, `NormalizeShipmentCriteria(mode, type, incoterm)`, for matching, the rule form and the Test Preview: trim + case-fold, and map legacy/AI values (`SEA`→`Sea`, `AIR`→`Air`; the AI extraction prompt emits upper-case `SEA|AIR`). If `shipment_mode` holds `LCL`/`FCL` (legacy rows; the Tally expense-mapping tests already use `ShipmentMode: "LCL"`) and `shipment_type` is blank, treat it as mode `Sea` + that type. Incoterm = first token, upper-cased (`"CIF Chennai"` → `CIF`). Rules keep separate Mode / Type / Incoterm dropdowns sourced from `options`, and the matcher compares `rule.ShipmentMode` to the normalized shipment mode and `rule.ShipmentType` to the normalized shipment type.
     - **[R1] Data-readiness check (run before seeding).** The Conditions tab gets a small "Shipment criteria audit": the distinct `(mode, type, incoterm)` combinations with shipment counts, with blanks and unknown values flagged. Bad master data gets fixed before users rely on the checklist.
     - **[R1]** Matching skips a rule whose expense type is soft-deleted or inactive, or whose default provider is soft-deleted, and the Conditions tab flags that rule.
   - **Additive deduplication:** If multiple active matching rules reference the same `expenseTypeId`:
     - Merge into one checklist item per `expenseTypeId`.
     - `isRequired = any(rule.IsRequired)`.
     - Pick highest specificity (`exact match count` over `*`) then lowest `sortOrder` for `defaultServiceProviderId` and `sortOrder`.
   - **Recorded detection:** Query active `expenses` (`deleted_at IS NULL`) for `shipment_id = ?`, grouped by `expense_type_id` (counting lines and summing `total_amount_paise` / `amount_paise`). Any `expenseTypeId` with `COUNT(*) > 0` is `RECORDED`; otherwise `MISSING` (or `WAIVED` if an active waiver exists **[R3]**).
   - **[R9] Performance:** add `BuildChecklists(shipments []Shipment)`. It loads active rules once, loads recorded `(shipment_id, expense_type_id)` pairs in one grouped query and waivers in another, and serves `ListShipments` and the wizard list (which already batch-loads expenses via `loadExpensesGrouped`). Never run one checklist query per row.

3. **Expenses Service RPCs (`backend/services/expenses/service.go` & `conditions.go`):**
   - `ListExpenseConditionRules() ([]models.ExpenseConditionRule, error)` (`PermDataRead`)
   - `CreateExpenseConditionRule(in models.ExpenseConditionRuleInput) (models.ExpenseConditionRule, error)` (`PermDataWrite`)
   - `UpdateExpenseConditionRule(id string, in models.ExpenseConditionRuleInput) (models.ExpenseConditionRule, error)` (`PermDataWrite`)
   - `DeleteExpenseConditionRule(id string) error` (`PermDataDelete`)
   - `SeedDefaultExpenseConditionRules() ([]models.ExpenseConditionRule, error)` (`PermDataWrite`)
   - `GetShipmentExpenseChecklist(shipmentID string) (models.ShipmentExpenseChecklist, error)` (`PermDataRead`)
   - **[R2]** `PreviewExpenseConditionRules(mode, shipmentType, incoterm string) ([]models.ShipmentExpenseChecklistItem, error)` (`PermDataRead`). The Test Preview bar uses exactly the backend matcher.
   - **[R3]** `WaiveShipmentExpense(shipmentID, expenseTypeID, reason string) error` / `UnwaiveShipmentExpense(shipmentID, expenseTypeID string) error` (`PermDataWrite`, audited, reason mandatory)
   - **[R7]** `ResolveExpenseTaxDefaults(serviceProviderID string, expenseTypeIDs []string) ([]models.ResolvedLineTax, error)` (`PermDataRead`): the canonical Go resolver, exposed to the UI
   - Update `ServiceProvider` CRUD (`ListServiceProviders`, `getServiceProviderByID`, `CreateServiceProvider`, `UpdateServiceProvider`) to persist/read `gst_treatment` and `default_gst_rate_bp`, and auto-populate `state` from GSTIN state code if `state` is blank on create/update. **[R6]** Validate the GSTIN format (`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`) and its check digit, with a clear error message. A blank GSTIN stays allowed for `UNREGISTERED`/`OVERSEAS`.
   - Update `ImportBulkCSV`: when CGST/SGST/IGST columns are blank in CSV, adapt `ExpenseType` defaults (and provider `default_gst_rate_bp` / `gst_treatment`) using active company GSTIN/state vs service provider GSTIN/state so bulk CSV imports get accurate CGST/SGST vs IGST automatically. **[R7]** `expenses.Service` has no company dependency today (`NewService(db, sec, aud, dir)`). Read GSTIN/state from the per-company `company_profile` table in the same DB, or inject a small `CompanyTaxIdentity` interface backed by `company.Service.GetActiveCompany()`. Pick one and use it for every caller.

4. **Shipment Wizard Readiness Integration (`backend/services/shipment_wizard/service.go`):**
   - In `GetShipmentState` / `buildFreezeReadiness`:
     - Evaluate `GetShipmentExpenseChecklist(sh.ID)`.
     - Attach `ExpenseChecklist` to `ShipmentWizardState` and `FreezeReadinessReport`.
     - If `len(snap.Expenses) == 0`: `EXPENSES_ENTRY` remains `PENDING` (unchanged).
     - If `len(snap.Expenses) > 0` AND `checklist.RequiredMissing > 0`:
       - **[R4] Do not change the `EXPENSES_ENTRY` status.** Activity statuses are persisted and can be *pinned* by the user (`is_status_pinned`): a pinned `COMPLETED` would hide the warning, and flipping the status would churn persisted rows and milestone progress. Instead, `buildFreezeReadiness` receives the checklist and fills `rep.MissingRequiredExpenses`, with `RequiresOverride = len(PendingItems) > 0 || len(BlockedItems) > 0 || len(MissingRequiredExpenses) > 0`. Dialog label: `"Missing required expenses (Sea / LCL / CIF): Warehouse Charges-LCL, LCL Charges"`.
       - **[R4]** On confirmation, append the missing list to `freeze_override_reason` and to the audit payload (`missingRequiredExpenses`), so it stays visible later who froze the shipment with which charges missing.
       - Because `FreezeShipment` only requires `ConfirmIncompleteFreeze = true` when `RequiresOverride == true`, freezing is **never hard-blocked**—it warns the user with the exact missing expense types and requires confirmation/override!
       - Also ensure `ListShipments` / `GetShipmentState` stays backwards-compatible with existing `wizard_test.go` (when no `expense_condition_rules` match or exist, `checklist.RequiredMissing == 0`, so all existing tests behave identically).

### 4.3 Shared GSTIN Supply-Type Helper (`backend/pkg/finance/gst/` or `expenses` + `frontend/src/lib/expense-calculator.ts`)

1. **Canonical Indian GST State Code Map (01–38, 97, 99):**
   - Backend + Frontend helper `StateFromGSTIN(gstin)` maps the 2-digit prefix (e.g., `33` → `Tamil Nadu`, `27` → `Maharashtra`, `29` → `Karnataka`, `07` → `Delhi`, `24` → `Gujarat`, etc.) to auto-fill State when typing a GSTIN in `ManageServiceProvidersDialog` / `ExpenseCatalogAndLedgerTabs`.
2. **Unified `resolveProviderTaxRates(expenseType, provider, company)` in `expense-calculator.ts`:**
   - Inputs: `et: ExpenseType`, `provider?: ServiceProvider`, `company?: { gstin?: string; state?: string }`.
   - Step 1: Determine base GST %:
     - If `provider?.gstTreatment` is `UNREGISTERED`, `EXEMPT`, `OVERSEAS` or `RCM`, return `{ cgstBp: 0, sgstBp: 0, igstBp: 0, tdsBp: et.defaultTdsRateBp, supplyType: 'exempt' }`.
     - Source GST rates always come from `et` defaults (**[R6]** no provider fallback rate).
   - Step 2: `supplyType = detectSupplyType(company?.gstin, company?.state, provider?.gstin, provider?.state)`.
   - Step 3: Adapt rates (`intra` → split into equal `CGST` + `SGST`; `inter` → combine into `IGST`; `unknown` → keep `et` / provider defaults).
   - Use this helper everywhere: `ExpensesPage` (Single + Batch + Paste Lines), `ExpenseLinesGrid` (on line ExpenseType change), and `StepExpensesPanel` in `StepDeliveryExpensesFreezePanels.tsx`.
3. **[R7] One source of truth.** Implement the resolver in Go (`backend/services/expenses/tax_resolver.go`, used by `ImportBulkCSV` and `ResolveExpenseTaxDefaults`) and mirror it in TS for instant UI feedback. Keep one shared fixture file (`testdata/gst_resolution_cases.json`: company GSTIN, provider GSTIN/state/treatment, ET rates → expected C/S/I bp) and run it in both `go test` and Vitest, so the two implementations cannot drift.
4. **[R7] Fix the existing `adaptExpenseTypeRatesForSupply` edge cases** (in TS and in the new Go helper):
   - An ET with *both* C/S and IGST defaults (e.g. 900/900/1800) is returned unchanged today, and the backend then rejects the save (`cannot combine CGST/SGST and IGST on the same expense line`). Resolve it as: `inter` → IGST = max(IGST, CGST+SGST), C/S = 0; `intra` → C = S = total/2, IGST = 0.
   - An odd IGST bp (e.g. 1801) splits to 900/901, and the backend rejects it (`CGST and SGST rates must match in automatic mode`). Validate in `CreateExpenseType`/`UpdateExpenseType`: CGST must equal SGST, and IGST must be even.
   - `unknown` keeps the ET defaults (unchanged behaviour), and the UI shows the amber hint from [R6].
5. **[R7] Soft mismatch warning on save.** If a line's tax heads contradict the provider's resolved supply type (e.g. IGST from an intra-state provider), show a non-blocking warning. Never block: legitimate exceptions exist (SEZ units, place-of-supply edge cases).

### 4.4 Frontend UI Changes

1. **Expenses Page — New `Expense Conditions` Tab (`frontend/src/pages/ExpensesPage.tsx` + new `frontend/src/components/expenses/ExpenseConditionsTab.tsx`):**
   - Displays all configured condition rules grouped/filterable by Mode, Type, Incoterm, and Expense Type.
   - Add / Edit / Delete / Toggle Active rule dialog (`Shipment Mode` dropdown with `All (*)` + `options.shipment_modes`, `Shipment Type` dropdown with `All (*)` + `options.shipment_types`, `Incoterm` dropdown with `All (*)` + `options.incoterms`, `Expense Type`, optional `Default Service Provider`, `Required` switch, `Sort Order`).
   - Button: **"Load Standard Rules (LCL / EXW / FCL / Air)"** (`SeedDefaultExpenseConditionRules`) for quick one-click setup, plus ability to customize or add rules for any mode.
   - Live **"Test Rules Preview"** bar (pick Mode + Type + Incoterm to preview the exact combined expense list). It calls `PreviewExpenseConditionRules` **[R2]**, so it can never disagree with the real checklist.
   - **[R1]** "Shipment criteria audit" panel (see §4.2.2).

2. **Auto-Populate & Missing-Expenses Checklist in Bill Entry (`ExpensesPage.tsx` & `StepDeliveryExpensesFreezePanels.tsx`):**
   - **Single Invoice Editor (`ExpensesPage.tsx`):**
     - When creating a new invoice (`!editingInv`) and a `shipmentId` is selected, fetch `GetShipmentExpenseChecklist(shipmentId)`.
     - Show a compact **Expected Expenses Status Banner** above the Expense Lines grid showing `Recorded` (green) vs `Missing` (amber) chips for the shipment's `(Mode / Type / Incoterm)`.
     - **[R10]** Pre-populate `draftLines` only with **missing** items whose rule `defaultServiceProviderId` equals the selected provider **or is empty**: a CHA bill should not be pre-filled with the transporter's lines. Pre-fill automatically when shipment + provider are first chosen on a new invoice and no amounts have been typed yet. After that, only the **"Load Missing Expected Lines"** button adds lines. It appends (never replaces) and skips types already in the draft, because the DB allows one active line per `(expense_invoice_id, expense_type_id)`. Tax heads are resolved from the selected provider's GSTIN vs the company GSTIN.
     - **[R10]** Mark these as `isSuggested` draft lines, with a subtle "Suggested" tag and the amount empty and focused. On save, suggested lines still at 0 are dropped automatically with a toast ("2 unused suggested lines removed"). This avoids the backend's `expense amount must be positive` error and saves the user from deleting lines by hand.
   - **Multi-Provider Batch Editor (`ExpensesPage.tsx`):**
     - Show the same Expected Expenses Status Banner for the shared `shipmentId`.
     - If missing expected rules have `defaultServiceProviderId` configured across different providers, offer **"Auto-Build Provider Bills from Missing Conditions"** (groups missing rules into one `BatchBill` card per default provider, or a general bill for rules without a default provider!).
   - **Shipment Wizard Step 6 (`StepExpensesPanel` in `StepDeliveryExpensesFreezePanels.tsx`):**
     - Show the **Expected vs Missing Expenses Checklist** card for the shipment. Each missing row has **Waive** (reason required) / **Undo waive** **[R3]**.
     - In `+ Add Expense Bill` modal, auto-populate missing expected lines (and fix `detectSupplyType` using `useCompany().currentCompany` + selected `ServiceProvider.gstin`!).
   - **Expenses Ledger Filter (`ExpensesPage.tsx`):**
     - When filtering the ledger by a specific shipment (`shipmentFilter`), display a slim **Shipment Expense Checklist** banner showing which required/optional expenses for that shipment are recorded vs still missing.

3. **Warning & Confirmation Before Freezing:**
   - **Shipment Wizard Step 7 (`StepFreezePanel` in `StepDeliveryExpensesFreezePanels.tsx`):**
     - Already shows `pendingItems` / `blockedItems` and opens `AlertDialogPrimitive` confirmation (`Confirm Incomplete Freeze` with optional override reason) when `requiresOverride === true`.
     - Enhance `Pending Clearance Items` & the Warning Dialog to show the exact `missingRequiredNames` list from `expenseChecklist` so the user sees specifically which required charges (e.g., `Warehouse Charges-LCL`) are still missing before confirming freeze.
   - **Shipments Page (`ShipmentsPage.tsx`):**
     - **[R5] Enforce on the backend, not only in the UI.** Today `ShipmentsPage.handleToggleFreeze` calls `shipment.Service.Freeze`, which only calls `repo.SetFrozen` and skips readiness entirely. A frontend-only check can be bypassed and drifts from Step 7. Change `shipment.Service.Freeze` to take `(id string, confirmMissingExpenses bool, reason string)`, or have ShipmentsPage call `shipment_wizard.FreezeShipment`. Either way, it returns a typed `ErrConfirmationRequired{MissingRequiredExpenses}` when required expenses are missing and no confirmation was given. The UI catches that error, shows the AlertDialog (**Cancel — go record expenses** / **Freeze anyway**, with an optional reason), then retries with confirmation. Also show a missing-expenses badge in Shipment Detail (`detail.expenses`).

4. **Service Provider GSTIN UI (`ManageServiceProvidersDialog.tsx` & `ExpenseCatalogAndLedgerTabs.tsx`):**
   - When typing a 15-char GSTIN (or 2+ leading digits), auto-fill `State` if empty or previously auto-derived.
   - Show a live **Tax Applicability Preview** badge next to GSTIN: e.g., `Intra-State · CGST + SGST` (when 2-digit prefix matches Company GSTIN), `Inter-State · IGST` (when different), or `Unregistered / Exempt · 0% GST`.
   - Add `GST Treatment` (`Auto (from GSTIN)`, `Unregistered (0% GST)`, `Exempt (0% GST)`, `Overseas / Import of service`, `Reverse charge (RCM)`) **[R6]**. There is no Default GST % input.

---

## 5. What Is Left to the Builder (Implementation Details)

- Exact Tailwind styling, table column widths, and icon choices within existing UI conventions (`shadcn/ui` + `lucide-react`).
- Wails Go-to-TS binding regeneration (`wails3 generate bindings` or updating `frontend/bindings/...` matching the repo's workflow).
- Exact wording of seed rule names beyond the canonical examples specified in §1.
- Unit & integration tests in Go (`expenses_test.go`, `wizard_test.go`, `migrations_audit_test.go`, `delete_protection_test.go`) and Vitest (`expense-calculator.test.ts`, `ExpensesReports.test.tsx`, `ShipmentWizard.test.tsx`).

---

## 6. Verification Scope

1. **Go backend tests:** `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/...`
   - Migration `0035` schema & table count (`191`) + delete protection for `expense_condition_rules`.
   - Additive rule matching (`LCL + CIF` = 4 charges; `LCL + EXW` = 4 charges + `Freight & Transport - Import SEA`; wildcard `*` matching across all modes).
   - Checklist recorded vs missing detection and `FreezeReadiness` warning (`RequiresOverride = true` when required expenses missing, freeze succeeds when `ConfirmIncompleteFreeze = true`).
   - Bulk CSV import supply-type resolution using provider GSTIN vs company GSTIN.
   - **[R1]** Normalization: `SEA`/`sea`/`Sea` all match; legacy `mode=LCL, type=''` matches `Sea/LCL` rules; a blank type produces a `criteriaWarnings` entry, not a silent empty list.
   - **[R3]** A waived item → status `WAIVED` and no freeze warning; waive is rejected on a frozen shipment.
   - **[R4]** A pinned `EXPENSES_ENTRY = COMPLETED` still gives `RequiresOverride = true` when required expenses are missing.
   - **[R5]** `shipment.Service.Freeze` without confirmation returns `ErrConfirmationRequired` when required expenses are missing, and succeeds with confirmation; the override reason contains the missing list.
   - **[R7]** The shared GST fixture passes in Go and in Vitest (33 vs 33 → C+S; 33 vs 29 → IGST; 900/900/1800 ET; odd bp rejected; OVERSEAS/RCM → 0%).
   - **[R9]** `ListShipments` with checklists runs a constant number of queries, whatever the row count.
2. **Frontend checks:** `npm run type-check`, `npm test`, `npm run build` in `frontend/`
   - `resolveProviderTaxRates` & GSTIN state-code derivation (`CGST+SGST` vs `IGST` vs `UNREGISTERED`).
   - `ExpenseConditionsTab` CRUD + test preview.
   - `ExpensesPage` & `StepExpensesPanel` auto-populate + missing checklist + `ShipmentsPage` freeze warning confirmation.

---

## 7. Review Log (2026-12-19)

The review checked this spec against the current code (`expenses/service.go`, `calculator.go`, `shipment_wizard/service.go`, `shipment/service.go`, `ShipmentsPage.tsx`, `StepDeliveryExpensesFreezePanels.tsx`, `expense-calculator.ts`, `options_repo.go`, migrations 0001–0034). These baseline claims were **confirmed**: migration `0035` is next; the audit test expects 34 migrations / 189 tables; `StepExpensesPanel` hardcodes `supplyType="unknown"`; `ImportBulkCSV` copies `ExpenseType` defaults with no supply-type adaptation; `FreezeShipment` already supports `ConfirmIncompleteFreeze` + override reason.

| # | Finding in code / gap in v1 | Change made in this spec |
|---|---|---|
| R1 | Shipment criteria values are inconsistent: options use `Sea`/`LCL`, AI extraction emits `SEA`/`AIR`, Tally mapping tests store `LCL`/`FCL` in `shipment_mode`, and incoterm is free text. Strict matching would silently miss rules. | `NormalizeShipmentCriteria` helper, canonical storage, `*`-only wildcard + CHECK, `criteriaWarnings` on the checklist, a "Shipment criteria audit" panel, and skipping of rules that point to inactive types. |
| R2 | The v1 test-preview bar would re-implement matching in the UI. | Backend `PreviewExpenseConditionRules` RPC. |
| R3 | Without a per-shipment exception, a shipment that genuinely has no warehouse charge (e.g. direct delivery) warns at every freeze, and users learn to click past the warning. | `shipment_expense_waivers` table, `WAIVED` status, Waive/Undo in the checklist (reason required, audited, locked after freeze). |
| R4 | v1 proposed flipping `EXPENSES_ENTRY` to `IN_PROGRESS`, but activity statuses are persisted and user-pinnable (`is_status_pinned`): a pinned `COMPLETED` would hide the warning. | Separate `MissingRequiredExpenses` feeding `RequiresOverride`; activity status untouched; the missing list is stored in the override reason and the audit record. |
| R5 | `ShipmentsPage` Freeze → `shipment.Service.Freeze` → `repo.SetFrozen` skips readiness entirely; a UI-only pre-check can be bypassed. | Backend-enforced confirmation (`ErrConfirmationRequired`), with the UI retrying after the user confirms. |
| R6 | A provider `default_gst_rate_bp` fallback would add GST to legitimately 0% heads (pure-agent reimbursements). Overseas forwarders (EXW freight) and RCM transporters have no treatment option. Existing providers may have a blank state. | Dropped the provider rate; added `OVERSEAS` and `RCM` treatments; GSTIN format + check-digit validation; SQL state backfill from the GSTIN prefix; "GSTIN missing" hint. |
| R7 | `adaptExpenseTypeRatesForSupply` passes through ETs that have both C/S and IGST set, and splits odd IGST bp unevenly; the backend then rejects the save with "cannot combine…" / "must match". The TS and Go logic would also drift. `expenses.Service` has no access to the company GSTIN. | Canonical Go resolver + TS mirror with shared JSON test vectors; edge-case fixes; ET rate validation; company GSTIN source decided once; non-blocking mismatch warning. |
| R8 | The seed action could create near-duplicate expense types (`Transport Charges-LCL` vs `Transport Charges - LCL`), each needing its own Tally mapping. | Preview dialog with fuzzy name matching; the user ticks what to create. |
| R9 | A per-row checklist in `ListShipments` would run N+1 queries. | `BuildChecklists` batch evaluation. |
| R10 | Pre-filling *all* missing lines into one vendor's bill is wrong when different vendors bill different heads, and zero-amount lines fail backend validation. | Pre-fill only lines for the selected provider (or with no default provider), `isSuggested` lines, and automatic dropping of unused 0-amount suggested lines on save. |

### Open questions for the user (answer before the plan is approved)

1. **Which incoterms should the four LCL local charges cover?** If those rules use incoterm `*`, DDP and DAP shipments would also expect them, even though under DDP the seller normally pays destination charges. Suggestion: create them for `CIF, CFR, CPT, CIP, FOB, FCA, EXW` explicitly, or keep `*` and Waive on the rare DDP/DAP shipment.
2. **Freight for FOB / FCA?** Like EXW, the importer pays main freight under FOB and FCA. Should `Freight & Transport - Import SEA` also be expected for `FOB` and `FCA`? Does EXW additionally need origin pickup / export clearance heads?
3. **Insurance:** under EXW/FOB/FCA/CFR/CPT the buyer insures. Since the app already has open-cover insurance (migration 0030), should an insurance expense be expected, or does open cover satisfy it?
4. **FCL, Air, Courier, Road presets:** please share the exact expense type names your team uses (e.g. the Air clearing / transport / warehouse heads) so the "Load Standard Rules" preset matches your catalog instead of creating new names.
5. **RCM transporters:** do any of your transport (GTA) providers bill under reverse charge? If none do, `RCM` can stay unused, but it costs nothing to add to the CHECK constraint now rather than in a later migration.
