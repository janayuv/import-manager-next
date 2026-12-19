# Design: Expense Condition Rules & Service Provider GSTIN Tax Resolution

**Date:** 2026-12-19
**Status:** Draft (Pending Builder Check & User Approval)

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
4. **Missing-Expenses Checklist & Freeze Warning:** Show a live checklist of expected vs recorded vs missing expenses on the Shipment Expenses view, Shipment Detail, Shipment Wizard Step 6, and **Shipment Wizard Step 7 (`FreezeReadinessReport`)** + **ShipmentsPage Freeze action**—**warning and requiring confirmation/override** (not hard-blocking freeze).
5. **Service Provider GSTIN-Driven CGST / SGST / IGST:**
   - Auto-derive Indian state from the 2-digit GSTIN prefix in the Service Provider UI.
   - Store optional provider GST configuration (`gst_treatment`: `AUTO` | `UNREGISTERED` | `EXEMPT`, `default_gst_rate_bp`) on `service_providers`.
   - Unify supply-type resolution (`intra` → `CGST + SGST`, `inter` → `IGST`, `unregistered/exempt` → `0%`) across `ExpensesPage` (Single + Batch), `StepExpensesPanel`, `Paste Lines`, and `ImportBulkCSV`.

### Non-Goals
- Hard-blocking shipment freeze when expected expenses are missing.
- Auto-creating zero-amount or placeholder `expense_invoices` in the database without user entry.
- Replacing `tally_expense_type_mappings` (Tally ledger mapping stays separate and unchanged).
- Overwriting already-saved `expense_invoices` or user-entered manual GST lines during edits.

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

2. **Alter `service_providers`:**
   - `ALTER TABLE service_providers ADD COLUMN gst_treatment TEXT NOT NULL DEFAULT 'AUTO' CHECK (gst_treatment IN ('AUTO','UNREGISTERED','EXEMPT'));`
   - `ALTER TABLE service_providers ADD COLUMN default_gst_rate_bp INTEGER NOT NULL DEFAULT 0 CHECK (default_gst_rate_bp >= 0 AND default_gst_rate_bp <= 10000);`
   - Semantics:
     - `AUTO` (default): Compare Provider GSTIN (first 2 digits) against active Company GSTIN (first 2 digits), falling back to state name comparison. Same → `intra` (`CGST + SGST`); different → `inter` (`IGST`). If neither GSTIN nor state resolves, keep `unknown` (ExpenseType defaults as-is).
     - `UNREGISTERED` or `EXEMPT`: Force `0%` CGST / `0%` SGST / `0%` IGST on Auto lines (unless user manually overrides on a line).
     - `default_gst_rate_bp > 0`: When an `ExpenseType` has `0` default GST rates (all three `default_*_rate_bp == 0`), use the provider's `default_gst_rate_bp` split by `intra`/`inter`; otherwise `ExpenseType`'s GST rate takes precedence (adapted to `intra`/`inter` by provider supply type).

3. **Delete Protection & Migration Audit Updates:**
   - Register `{ChildTable: "expense_condition_rules", FKColumn: "expense_type_id"}` under `"expense_types"` and `{ChildTable: "expense_condition_rules", FKColumn: "default_service_provider_id"}` under `"service_providers"` in `backend/database/integrity/dependency_guard.go` (`ParentChildRegistry`).
   - Add matching `BEFORE DELETE` protection triggers on `expense_types` / `service_providers` if needed for physical deletes, following `0013_foreign_key_delete_protection.sql`.
   - Update `backend/database/migrations/migrations_audit_test.go` (`CurrentVersion` = `35`, table count = `190`).
   - **Seeding safety:** Do *not* unconditionally insert dummy `expense_types` or `expense_condition_rules` inside migration `0035` in a way that breaks existing Go/Vitest tests expecting empty catalogs on fresh DBs. Instead, provide an explicit **"Seed Standard Rules / Preset"** RPC + UI action (`SeedDefaultExpenseConditionRules`) that idempotently creates missing standard `ExpenseType` entries (e.g. `Transport Charges-LCL`, `Clearing & Forwarding LCL`, `LCL Charges`, `Warehouse Charges-LCL`, `Freight & Transport - Import SEA`, plus FCL/Air equivalents) and links them to condition rules on user request, while keeping `expense_condition_rules` CRUD available from an empty state too.

### 4.2 Backend Models & Services (`backend/models/expense.go`, `backend/services/expenses/`, `backend/services/shipment_wizard/`)

1. **Models (`backend/models/expense.go`):**
   - Extend `ServiceProvider` and `ServiceProviderInput` with `GSTTreatment string` (`gstTreatment`) and `DefaultGSTRateBP int64` (`defaultGstRateBp`).
   - Add:
     - `ExpenseConditionRule` & `ExpenseConditionRuleInput`
     - `ShipmentExpenseChecklistItem` (`ruleId`, `ruleName`, `expenseTypeId`, `expenseTypeName`, `defaultServiceProviderId`, `defaultServiceProviderName`, `isRequired`, `sortOrder`, `matchedCriteria`, `status`: `"RECORDED"` | `"MISSING"`, `recordedAmountPaise`, `recordedInvoiceCount`, `defaultCgstRateBp`, `defaultSgstRateBp`, `defaultIgstRateBp`, `defaultTdsRateBp`)
     - `ShipmentExpenseChecklist` (`shipmentId`, `shipmentMode`, `shipmentType`, `incoterm`, `items`, `requiredTotal`, `requiredRecorded`, `requiredMissing`, `optionalTotal`, `optionalMissing`, `missingRequiredNames`, `isComplete`)
   - Update `backend/models/shipment_wizard.go`:
     - Add `ExpenseChecklist *models.ShipmentExpenseChecklist` (`expenseChecklist,omitempty`) to `ShipmentWizardState` and `FreezeReadinessReport` (or `missingRequiredExpenses` list on `FreezeReadinessReport`) so Step 6 and Step 7 always carry live checklist status.

2. **Rule Matching & Additive Merge (`backend/services/expenses/conditions.go`):**
   - `MatchesCondition(rule, shipmentMode, shipmentType, incoterm) bool`:
     - Each criterion matches case-insensitively when `ruleVal == "" || ruleVal == "*"` OR `strings.EqualFold(ruleVal, shipmentVal)`.
     - Special convenience: if a user configures `shipmentMode = "LCL"` (matching how Tally Mode Mapping treats `LCL`/`FCL`) while leaving `shipmentType = "*"`, also match against `shipment.ShipmentType` if `shipment.ShipmentMode` doesn't match, OR enforce strict `shipmentMode` vs `shipmentType` in the UI dropdowns (`Sea`, `Air`, `Road`, `Rail`, `Courier` for Mode; `LCL`, `FCL`, `Air Cargo`, `Courier`, `Breakbulk` for Type) so ambiguity doesn't happen in the first place. **Decision:** Keep `shipment_mode` and `shipment_type` as separate, clearly labeled dropdowns sourced from `options` (`shipment_modes` + `shipment_types` + `incoterms`) in the Condition Rule form, AND in matching, compare `rule.ShipmentMode` to `sh.ShipmentMode` and `rule.ShipmentType` to `sh.ShipmentType`.
   - **Additive deduplication:** If multiple active matching rules reference the same `expenseTypeId`:
     - Merge into one checklist item per `expenseTypeId`.
     - `isRequired = any(rule.IsRequired)`.
     - Pick highest specificity (`exact match count` over `*`) then lowest `sortOrder` for `defaultServiceProviderId` and `sortOrder`.
   - **Recorded detection:** Query active `expenses` (`deleted_at IS NULL`) for `shipment_id = ?`, grouped by `expense_type_id` (counting lines and summing `total_amount_paise` / `amount_paise`). Any `expenseTypeId` with `COUNT(*) > 0` is `RECORDED`; otherwise `MISSING`.

3. **Expenses Service RPCs (`backend/services/expenses/service.go` & `conditions.go`):**
   - `ListExpenseConditionRules() ([]models.ExpenseConditionRule, error)` (`PermDataRead`)
   - `CreateExpenseConditionRule(in models.ExpenseConditionRuleInput) (models.ExpenseConditionRule, error)` (`PermDataWrite`)
   - `UpdateExpenseConditionRule(id string, in models.ExpenseConditionRuleInput) (models.ExpenseConditionRule, error)` (`PermDataWrite`)
   - `DeleteExpenseConditionRule(id string) error` (`PermDataDelete`)
   - `SeedDefaultExpenseConditionRules() ([]models.ExpenseConditionRule, error)` (`PermDataWrite`)
   - `GetShipmentExpenseChecklist(shipmentID string) (models.ShipmentExpenseChecklist, error)` (`PermDataRead`)
   - Update `ServiceProvider` CRUD (`ListServiceProviders`, `getServiceProviderByID`, `CreateServiceProvider`, `UpdateServiceProvider`) to persist/read `gst_treatment` and `default_gst_rate_bp`, and auto-populate `state` from GSTIN state code if `state` is blank on create/update.
   - Update `ImportBulkCSV`: when CGST/SGST/IGST columns are blank in CSV, adapt `ExpenseType` defaults (and provider `default_gst_rate_bp` / `gst_treatment`) using active company GSTIN/state vs service provider GSTIN/state so bulk CSV imports get accurate CGST/SGST vs IGST automatically.

4. **Shipment Wizard Readiness Integration (`backend/services/shipment_wizard/service.go`):**
   - In `GetShipmentState` / `buildFreezeReadiness`:
     - Evaluate `GetShipmentExpenseChecklist(sh.ID)`.
     - Attach `ExpenseChecklist` to `ShipmentWizardState` and `FreezeReadinessReport`.
     - If `len(snap.Expenses) == 0`: `EXPENSES_ENTRY` remains `PENDING` (unchanged).
     - If `len(snap.Expenses) > 0` AND `checklist.RequiredMissing > 0`:
       - Mark `EXPENSES_ENTRY` activity status as `IN_PROGRESS` (or add a sub-status/warning in `FreezeReadinessReport.PendingItems` with a clear label/reason listing `checklist.MissingRequiredNames`, e.g., `"Missing required expenses (LCL / CIF): Warehouse Charges-LCL, LCL Charges"`), so `FreezeReadiness.RequiresOverride = true`.
       - Because `FreezeShipment` only requires `ConfirmIncompleteFreeze = true` when `RequiresOverride == true`, freezing is **never hard-blocked**—it warns the user with the exact missing expense types and requires confirmation/override!
       - Also ensure `ListShipments` / `GetShipmentState` stays backwards-compatible with existing `wizard_test.go` (when no `expense_condition_rules` match or exist, `checklist.RequiredMissing == 0`, so all existing tests behave identically).

### 4.3 Shared GSTIN Supply-Type Helper (`backend/pkg/finance/gst/` or `expenses` + `frontend/src/lib/expense-calculator.ts`)

1. **Canonical Indian GST State Code Map (01–38, 97, 99):**
   - Backend + Frontend helper `StateFromGSTIN(gstin)` maps the 2-digit prefix (e.g., `33` → `Tamil Nadu`, `27` → `Maharashtra`, `29` → `Karnataka`, `07` → `Delhi`, `24` → `Gujarat`, etc.) to auto-fill State when typing a GSTIN in `ManageServiceProvidersDialog` / `ExpenseCatalogAndLedgerTabs`.
2. **Unified `resolveProviderTaxRates(expenseType, provider, company)` in `expense-calculator.ts`:**
   - Inputs: `et: ExpenseType`, `provider?: ServiceProvider`, `company?: { gstin?: string; state?: string }`.
   - Step 1: Determine base GST %:
     - If `provider?.gstTreatment === 'UNREGISTERED' || provider?.gstTreatment === 'EXEMPT'`, return `{ cgstBp: 0, sgstBp: 0, igstBp: 0, tdsBp: et.defaultTdsRateBp, supplyType: 'exempt' }`.
     - Choose source GST rates: use `et` defaults if `(et.defaultCgstRateBp + et.defaultSgstRateBp + et.defaultIgstRateBp) > 0`; otherwise, if `(provider?.defaultGstRateBp ?? 0) > 0`, seed IGST = `provider.defaultGstRateBp` so step 2 splits/assigns it cleanly!
   - Step 2: `supplyType = detectSupplyType(company?.gstin, company?.state, provider?.gstin, provider?.state)`.
   - Step 3: Adapt rates (`intra` → split into equal `CGST` + `SGST`; `inter` → combine into `IGST`; `unknown` → keep `et` / provider defaults).
   - Use this helper everywhere: `ExpensesPage` (Single + Batch + Paste Lines), `ExpenseLinesGrid` (on line ExpenseType change), and `StepExpensesPanel` in `StepDeliveryExpensesFreezePanels.tsx`.

### 4.4 Frontend UI Changes

1. **Expenses Page — New `Expense Conditions` Tab (`frontend/src/pages/ExpensesPage.tsx` + new `frontend/src/components/expenses/ExpenseConditionsTab.tsx`):**
   - Displays all configured condition rules grouped/filterable by Mode, Type, Incoterm, and Expense Type.
   - Add / Edit / Delete / Toggle Active rule dialog (`Shipment Mode` dropdown with `All (*)` + `options.shipment_modes`, `Shipment Type` dropdown with `All (*)` + `options.shipment_types`, `Incoterm` dropdown with `All (*)` + `options.incoterms`, `Expense Type`, optional `Default Service Provider`, `Required` switch, `Sort Order`).
   - Button: **"Load Standard Rules (LCL / EXW / FCL / Air)"** (`SeedDefaultExpenseConditionRules`) for quick one-click setup, plus ability to customize or add rules for any mode.
   - Live **"Test Rules Preview"** bar (pick Mode + Type + Incoterm to preview the exact combined expense list).

2. **Auto-Populate & Missing-Expenses Checklist in Bill Entry (`ExpensesPage.tsx` & `StepDeliveryExpensesFreezePanels.tsx`):**
   - **Single Invoice Editor (`ExpensesPage.tsx`):**
     - When creating a new invoice (`!editingInv`) and a `shipmentId` is selected, fetch `GetShipmentExpenseChecklist(shipmentId)`.
     - Show a compact **Expected Expenses Status Banner** above the Expense Lines grid showing `Recorded` (green) vs `Missing` (amber) chips for the shipment's `(Mode / Type / Incoterm)`.
     - Automatically pre-populate `draftLines` with the **missing** matching expense lines (each with amount `'0'` or focused for quick entry, and tax rates resolved from the selected Service Provider's GSTIN vs Company GSTIN), **only when the user hasn't yet entered amounts/edits** (and provide a `"Load Missing Expected Lines"` button so they can trigger or reset anytime without losing typed amounts).
     - Note on zero-amount prefilled lines: keep existing validation requiring positive amount on saved lines, or add a quick inline `Remove unused lines` / `x` delete button (already present) so if a single vendor bill only covers 2 of the 4 LCL charges, the user enters amounts for those 2 and removes the other 2 (or uses Multi-Provider Batch!).
   - **Multi-Provider Batch Editor (`ExpensesPage.tsx`):**
     - Show the same Expected Expenses Status Banner for the shared `shipmentId`.
     - If missing expected rules have `defaultServiceProviderId` configured across different providers, offer **"Auto-Build Provider Bills from Missing Conditions"** (groups missing rules into one `BatchBill` card per default provider, or a general bill for rules without a default provider!).
   - **Shipment Wizard Step 6 (`StepExpensesPanel` in `StepDeliveryExpensesFreezePanels.tsx`):**
     - Show the **Expected vs Missing Expenses Checklist** card for the shipment.
     - In `+ Add Expense Bill` modal, auto-populate missing expected lines (and fix `detectSupplyType` using `useCompany().currentCompany` + selected `ServiceProvider.gstin`!).
   - **Expenses Ledger Filter (`ExpensesPage.tsx`):**
     - When filtering the ledger by a specific shipment (`shipmentFilter`), display a slim **Shipment Expense Checklist** banner showing which required/optional expenses for that shipment are recorded vs still missing.

3. **Warning & Confirmation Before Freezing:**
   - **Shipment Wizard Step 7 (`StepFreezePanel` in `StepDeliveryExpensesFreezePanels.tsx`):**
     - Already shows `pendingItems` / `blockedItems` and opens `AlertDialogPrimitive` confirmation (`Confirm Incomplete Freeze` with optional override reason) when `requiresOverride === true`.
     - Enhance `Pending Clearance Items` & the Warning Dialog to show the exact `missingRequiredNames` list from `expenseChecklist` so the user sees specifically which required charges (e.g., `Warehouse Charges-LCL`) are still missing before confirming freeze.
   - **Shipments Page (`ShipmentsPage.tsx`):**
     - When clicking **Freeze** on a shipment (table row or detail dialog), check `GetShipmentExpenseChecklist(sh.id)` first: if `requiredMissing > 0`, open a confirmation `AlertDialog` warning which required expenses are missing and letting the user either **Cancel** (go record expenses) or **Confirm Freeze Anyway**! Also show the missing-expenses warning badge in Shipment Detail (`detail.expenses`).

4. **Service Provider GSTIN UI (`ManageServiceProvidersDialog.tsx` & `ExpenseCatalogAndLedgerTabs.tsx`):**
   - When typing a 15-char GSTIN (or 2+ leading digits), auto-fill `State` if empty or previously auto-derived.
   - Show a live **Tax Applicability Preview** badge next to GSTIN: e.g., `Intra-State · CGST + SGST` (when 2-digit prefix matches Company GSTIN), `Inter-State · IGST` (when different), or `Unregistered / Exempt · 0% GST`.
   - Add `GST Treatment` (`Auto (from GSTIN)`, `Unregistered (0% GST)`, `Exempt (0% GST)`) and optional `Default GST %` (`defaultGstRateBp`) inputs.

---

## 5. What Is Left to the Builder (Implementation Details)

- Exact Tailwind styling, table column widths, and icon choices within existing UI conventions (`shadcn/ui` + `lucide-react`).
- Wails Go-to-TS binding regeneration (`wails3 generate bindings` or updating `frontend/bindings/...` matching the repo's workflow).
- Exact wording of seed rule names beyond the canonical examples specified in §1.
- Unit & integration tests in Go (`expenses_test.go`, `wizard_test.go`, `migrations_audit_test.go`, `delete_protection_test.go`) and Vitest (`expense-calculator.test.ts`, `ExpensesReports.test.tsx`, `ShipmentWizard.test.tsx`).

---

## 6. Verification Scope

1. **Go backend tests:** `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/...`
   - Migration `0035` schema & table count (`190`) + delete protection for `expense_condition_rules`.
   - Additive rule matching (`LCL + CIF` = 4 charges; `LCL + EXW` = 4 charges + `Freight & Transport - Import SEA`; wildcard `*` matching across all modes).
   - Checklist recorded vs missing detection and `FreezeReadiness` warning (`RequiresOverride = true` when required expenses missing, freeze succeeds when `ConfirmIncompleteFreeze = true`).
   - Bulk CSV import supply-type resolution using provider GSTIN vs company GSTIN.
2. **Frontend checks:** `npm run type-check`, `npm test`, `npm run build` in `frontend/`
   - `resolveProviderTaxRates` & GSTIN state-code derivation (`CGST+SGST` vs `IGST` vs `UNREGISTERED`).
   - `ExpenseConditionsTab` CRUD + test preview.
   - `ExpensesPage` & `StepExpensesPanel` auto-populate + missing checklist + `ShipmentsPage` freeze warning confirmation.
