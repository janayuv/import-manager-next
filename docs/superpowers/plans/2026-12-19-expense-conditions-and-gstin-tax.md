# Expense Condition Rules & Service Provider GSTIN Tax Resolution Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add Cargo Category + Incoterm expense condition rules (with auto-populated bill lines, per-shipment checklists/waivers, and warn-and-confirm freeze checks on all freeze paths) plus unified Service Provider GSTIN-based CGST/SGST vs IGST resolution across the desktop ERP.

**Architecture:** A new `expense_condition_rules` + `expense_check_exempt_incoterms` + `shipment_expense_waivers` schema (migration `0035`) powers additive rule evaluation in `backend/services/expenses/conditions.go`, while `tax_resolver.go` and a mirrored `expense-calculator.ts` helper resolve intra/inter/exempt/RCM GST from Provider GSTIN vs Company GSTIN. Both `shipment_wizard.Service.FreezeShipment` and `shipment.Service.Freeze` enforce the warn-and-confirm freeze check in the backend.

**Tech Stack:** Go `1.26`, SQLCipher (`go-sqlcipher/v4`), Wails v3, React `19`, TypeScript `5.8`, Vitest, `shadcn/ui`.

**Spec:** `docs/superpowers/specs/2026-12-19-expense-conditions-and-gstin-tax-design.md`

## Global Constraints

- Cargo categories are strictly `LCL`, `FCL`, `AIR` (plus `*` in rules); Courier and DHL map to `AIR`.
- `DDP` and `DAP` are seeded as no-expense incoterms (`expense_check_exempt_incoterms`); exempt shipments produce an empty checklist and never warn on freeze.
- Missing required expenses at freeze MUST **warn and require confirmation**, never hard-block.
- `EXPENSES_ENTRY` activity status in `shipment_wizard` must NOT be mutated by missing-expense rules (freeze readiness uses `FreezeReadinessReport.MissingRequiredExpenses` and `ExpenseCriteriaWarnings` directly).
- Preset (`SeedStandardExpenseConditionRules`) links **existing** `expense_types` by case-insensitive trimmed name and never auto-creates `expense_types`.
- There is **no** provider default GST rate; tax rates always come from `expense_types`, while `service_providers.gst_treatment` + `gstin` decide CGST+SGST vs IGST vs 0%.
- All integer money/rate math stays in integer paise and basis points (`bp`), with whole-rupee rounding (`money.RoundNearestRupee`).

## Review Focus

1. **Legacy shipments with `LCL`/`FCL` in `shipment_mode` or `SEA` with blank `shipment_type`:** `DeriveCargoCategory` must classify legacy `LCL` in `shipment_mode` as `LCL`, and `Sea` with blank `shipment_type` as `""` with a `criteriaWarnings` freeze warning (tested in Task 3 & Task 4).
2. **Existing `expense_types` with both CGST/SGST and IGST > 0 (e.g. `900/900/1800`) or odd IGST bp (`1801`):** `adaptRatesForSupply` must never emit combined CGST+SGST+IGST or mismatched CGST!=SGST, and `Create/UpdateExpenseType` must reject odd IGST bp (tested in Task 2).
3. **Waiving an expense on a frozen shipment or with empty reason:** `WaiveShipmentExpense` / `UnwaiveShipmentExpense` must reject frozen shipments and empty reasons (tested in Task 3).
4. **ShipmentsPage direct freeze path bypassing Wizard:** `shipment.Service.Freeze` without `confirmIncomplete=true` must return `ErrConfirmationRequired` when required expenses are missing, and `ShipmentsPage` must catch it and show the confirmation dialog (tested in Task 4 & Task 7).
5. **Auto-populated `0`-amount suggested lines left untouched on save:** Saving a bill with unused `Suggested` lines at `0` must drop them cleanly without failing positive-amount validation, and notify the user via toast (tested in Task 7).

---

### Task 1: Database Migration 0035, Delete Protection, and Migration Audit Test

**Files:**
- Create: `backend/database/migrations/sql/0035_expense_conditions_and_provider_gst.sql`
- Modify: `backend/database/integrity/dependency_guard.go:50-58`
- Modify: `backend/database/migrations/migrations_audit_test.go:25-60`
- Test: `backend/database/migrations/migrations_audit_test.go`
- Test: `backend/database/integrity/delete_protection_test.go`

**Interfaces:**
- Produces SQL tables: `expense_condition_rules`, `expense_check_exempt_incoterms`, `shipment_expense_waivers`
- Produces column: `service_providers.gst_treatment` (`'AUTO'|'UNREGISTERED'|'EXEMPT'|'OVERSEAS'|'RCM'`)

- [ ] **Step 1: Write the failing migration & delete-protection tests**

In `backend/database/migrations/migrations_audit_test.go`, update `TestReconciledAuthoritativeTableInventory` to expect `CurrentVersion == 35` and `len(tables) == 192`, and add `TestMigration0035_ExpenseConditionsAndProviderStateBackfill`:
```go
func TestMigration0035_ExpenseConditionsAndProviderStateBackfill(t *testing.T) {
	// Run migrations 1..34, insert provider with gstin '07AAJCC7180M1Z5' and state 'South West Delhi',
	// plus '33ANGPK4730Q1ZP' and state 'Tamilnadu'.
	// Run migration 35.
	// Assert exempt_incoterms contains 'DDP' and 'DAP'.
	// Assert provider states normalized to 'Delhi' and 'Tamil Nadu', and gst_treatment == 'AUTO'.
}
```
In `backend/database/integrity/delete_protection_test.go`, add assertions checking `CheckDependencies` blocks deleting an `expense_types` row referenced by `expense_condition_rules` or `shipment_expense_waivers`, and a `service_providers` row referenced by `expense_condition_rules.default_service_provider_id`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/database/migrations/... ./backend/database/integrity/... -v`
Expected: FAIL (`expected 35 applied migrations, got 34`).

- [ ] **Step 3: Create `backend/database/migrations/sql/0035_expense_conditions_and_provider_gst.sql`**

Include:
1. `CREATE TABLE IF NOT EXISTS expense_condition_rules (...)` with `cargo_category IN ('*','AIR','FCL','LCL')`, `incoterm COLLATE NOCASE CHECK (incoterm <> '')`, `expense_type_id REFERENCES expense_types(id)`, `default_service_provider_id REFERENCES service_providers(id)`, `is_required`, `sort_order`, `is_active`, `remarks`, `created_at`, `updated_at`, `deleted_at`, `deleted_by`, plus `idx_ecr_active_unique` and `idx_ecr_lookup`.
2. `CREATE TABLE IF NOT EXISTS expense_check_exempt_incoterms (incoterm TEXT PRIMARY KEY COLLATE NOCASE, created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')), created_by TEXT NOT NULL DEFAULT 'system');` and `INSERT OR IGNORE INTO expense_check_exempt_incoterms (incoterm) VALUES ('DDP'), ('DAP');`.
3. `CREATE TABLE IF NOT EXISTS shipment_expense_waivers (...)` with `idx_sew_active` on `(shipment_id, expense_type_id) WHERE deleted_at IS NULL`.
4. `ALTER TABLE service_providers ADD COLUMN gst_treatment TEXT NOT NULL DEFAULT 'AUTO' CHECK (gst_treatment IN ('AUTO','UNREGISTERED','EXEMPT','OVERSEAS','RCM'));`
5. `UPDATE service_providers SET state = CASE substr(UPPER(TRIM(gstin)),1,2) ... END WHERE length(TRIM(COALESCE(gstin,''))) = 15 AND substr(UPPER(TRIM(gstin)),1,2) IN (...);` covering all Indian GST state codes (`01`–`38`, `97`, `99`).
6. `BEFORE DELETE` triggers on `expense_types`, `service_providers`, and `shipments` mirroring `0013_foreign_key_delete_protection.sql` for `expense_condition_rules` and `shipment_expense_waivers`.

- [ ] **Step 4: Update `ParentChildRegistry` in `backend/database/integrity/dependency_guard.go`**

Add `{ChildTable: "expense_condition_rules", FKColumn: "default_service_provider_id"}` to `"service_providers"`, `{ChildTable: "expense_condition_rules", FKColumn: "expense_type_id"}` and `{ChildTable: "shipment_expense_waivers", FKColumn: "expense_type_id"}` to `"expense_types"`, and `{ChildTable: "shipment_expense_waivers", FKColumn: "shipment_id"}` to `"shipments"`.

- [ ] **Step 5: Run tests to verify they pass**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/database/migrations/... ./backend/database/integrity/... -v`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add backend/database/migrations/sql/0035_expense_conditions_and_provider_gst.sql backend/database/integrity/dependency_guard.go backend/database/migrations/migrations_audit_test.go backend/database/integrity/delete_protection_test.go
git commit -m "feat(db): add migration 0035 for expense condition rules, waivers, and provider GST"
```

---

### Task 2: Shared GSTIN Validator, State Map, and Tax Resolver (Go + TS + Fixture)

**Files:**
- Create: `testdata/gst_resolution_cases.json`
- Create: `backend/services/expenses/tax_resolver.go`
- Create: `backend/services/expenses/tax_resolver_test.go`
- Modify: `backend/models/expense.go:4-45`
- Modify: `backend/services/expenses/service.go:65-215, 252-332, 372-395, 1493-1645`
- Modify: `frontend/src/lib/expense-calculator.ts:22-67`
- Modify: `frontend/src/lib/expense-calculator.test.ts`

**Interfaces:**
- Produces Go: `ValidateGSTINWithCheckDigit(gstin string) error`, `StateFromGSTIN(gstin string) (string, bool)`, `ResolveExpenseTaxDefaults(serviceProviderID string, expenseTypeIDs []string) (models.ExpenseTaxResolution, error)`, `ResolveLineTaxRates(et models.ExpenseType, sp models.ServiceProvider, companyGSTIN, companyState string) models.ResolvedTaxRates`
- Produces TS: `validateGstinCheckDigit(gstin: string): boolean`, `stateFromGstin(gstin?: string): string`, `resolveProviderTaxRates(et: ExpenseType, provider?: ServiceProvider | null, company?: { gstin?: string; state?: string } | null): { cgstBp: number; sgstBp: number; igstBp: number; tdsBp: number; supplyType: 'intra' | 'inter' | 'unknown' | 'exempt' | 'overseas' | 'rcm' }`

- [ ] **Step 1: Create shared fixture `testdata/gst_resolution_cases.json` and failing tests**

Create `testdata/gst_resolution_cases.json` covering:
- `33` vs `33` (`MANTHRA SHIPPING` case) → `intra`, 900/900/0
- `33` vs `07` (`CU Global` case, including freight head) → `inter`, 0/0/1800
- Blank GSTINs with `Tamilnadu` vs `Tamil Nadu` → `intra` (space/case-insensitive state fallback)
- ExpenseType with `900/900/1800` → `intra` yields `900/900/0`, `inter` yields `0/0/1800`
- `OVERSEAS`, `RCM`, `UNREGISTERED`, `EXEMPT` → `0/0/0`
- GSTIN check-digit validation (`07AAJCC7180M1Z5` valid, `33ANGPK4730Q1ZP` valid, `33ANGPK4730Q1Z0` invalid check digit).

Write `backend/services/expenses/tax_resolver_test.go` (reading `../../../testdata/gst_resolution_cases.json`, testing `ValidateGSTINWithCheckDigit`, `ResolveExpenseTaxDefaults`, `CreateExpenseType` rejecting odd IGST bp `1801` or `CGST != SGST`, and `ImportBulkCSV` with blank tax columns resolving `IGST` for out-of-state provider).
Update `frontend/src/lib/expense-calculator.test.ts` to run the same `gst_resolution_cases.json` fixture against `resolveProviderTaxRates` and `validateGstinCheckDigit`.

- [ ] **Step 2: Run Go and Vitest tests to verify they fail**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/expenses/... -run "TestTaxResolver|TestGSTIN|TestImportBulkCSVSupplyType" -v`
Run: `cd frontend; npm test -- src/lib/expense-calculator.test.ts`
Expected: FAIL (undefined functions).

- [ ] **Step 3: Implement `backend/models/expense.go` updates & `backend/services/expenses/tax_resolver.go`**

In `backend/models/expense.go`, add `GSTTreatment string` (`json:"gstTreatment"`) to `ServiceProvider` and `ServiceProviderInput`, plus `ResolvedTaxRates` and `ExpenseTaxResolution` structs.
In `backend/services/expenses/tax_resolver.go`:
- Canonical Indian GST state map (`01`–`38`, `97`, `99`).
- `ValidateGSTINWithCheckDigit` using standard mod-36 GSTIN check-digit algorithm.
- `NormalizeStateName` (strips spaces & lowercases so `"Tamilnadu"` == `"Tamil Nadu"`).
- `ResolveSupplyType(companyGSTIN, companyState, providerGSTIN, providerState, gstTreatment)` and `AdaptRatesForSupply(et, supplyType)` fixing both `C+S+I` overlap (`inter` → `max(IGST, C+S)`, `intra` → `C=S=total/2`) and `0%` for `UNREGISTERED`/`EXEMPT`/`OVERSEAS`/`RCM`.
- `getCompanyTaxIdentity()` reading `SELECT COALESCE(gstin,''), COALESCE(state,'') FROM company_profile ORDER BY created_at DESC LIMIT 1`.
- Exported RPC `(s *Service) ResolveExpenseTaxDefaults(serviceProviderID string, expenseTypeIDs []string) (models.ExpenseTaxResolution, error)`.

- [ ] **Step 4: Update `backend/services/expenses/service.go`**

- Update `ListServiceProviders`, `getServiceProviderByID`, `CreateServiceProvider`, `UpdateServiceProvider` to read/write `gst_treatment` (default `'AUTO'`), validate GSTIN with `ValidateGSTINWithCheckDigit`, require GSTIN unless `gstTreatment` is `UNREGISTERED` or `OVERSEAS` (or allow blank for backward-compat if `state` is provided? Wait: spec §4.7 item 7 says *"A blank GSTIN is allowed only for `UNREGISTERED` / `OVERSEAS`"* — enforce that in `CreateServiceProvider` / `UpdateServiceProvider` when `gstTreatment` is explicitly set or in UI, while keeping existing Go tests that create providers with blank GSTINs working if `gstTreatment == ""`? Check existing tests: `CreateServiceProvider` in `expenses_test.go` / `tally` tests! If existing tests pass blank GSTIN without `gstTreatment`, check `expenses_test.go` before enforcing blank GSTIN rejection in backend; if existing tests omit GSTIN, enforce it in `Service` only when `gstTreatment` is `AUTO`/`EXEMPT`/`RCM` or update any test fixtures—actually, let's check during Step 5!).
- Always derive `state` from GSTIN prefix when a valid 15-char GSTIN is supplied, and record old state in audit log on update.
- In `validateRateBPs` (used by `CreateExpenseType` / `UpdateExpenseType`), validate `cgst == sgst` and `igst % 2 == 0`.
- In `ImportBulkCSV`, when all 3 GST CSV columns (`CGST Amount`, `SGST Amount`, `IGST Amount`) are empty, resolve rates via `ResolveLineTaxRates(et, sp, compGSTIN, compState)`.

- [ ] **Step 5: Update `frontend/src/lib/expense-calculator.ts`**

Add `GST_STATE_CODES`, `stateFromGstin`, `validateGstinCheckDigit`, `resolveProviderTaxRates`, and fix `adaptExpenseTypeRatesForSupply` for combined `C+S+I` rates and space-insensitive state fallback.

- [ ] **Step 6: Run tests to verify they pass**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/expenses/... -v`
Run: `cd frontend; npm test -- src/lib/expense-calculator.test.ts`
Expected: PASS.

- [ ] **Step 7: Commit**

```bash
git add testdata/gst_resolution_cases.json backend/models/expense.go backend/services/expenses/tax_resolver.go backend/services/expenses/tax_resolver_test.go backend/services/expenses/service.go frontend/src/lib/expense-calculator.ts frontend/src/lib/expense-calculator.test.ts
git commit -m "feat(expenses): add unified GSTIN state/supply-type tax resolver"
```

---

### Task 3: Cargo Category Derivation, Condition Rules CRUD, Standard Preset, Waivers, and Checklist Engine

**Files:**
- Modify: `backend/models/expense.go`
- Create: `backend/services/expenses/conditions.go`
- Create: `backend/services/expenses/conditions_test.go`

**Interfaces:**
- Produces Go:
  - `DeriveCargoCategory(mode, shipmentType string) string`
  - `NormalizeIncoterm(incoterm string) string`
  - `(s *Service) ListExpenseConditionRules() ([]models.ExpenseConditionRule, error)`
  - `(s *Service) CreateExpenseConditionRule(in models.ExpenseConditionRuleInput) (models.ExpenseConditionRule, error)`
  - `(s *Service) UpdateExpenseConditionRule(id string, in models.ExpenseConditionRuleInput) (models.ExpenseConditionRule, error)`
  - `(s *Service) DeleteExpenseConditionRule(id string) error`
  - `(s *Service) ListExpenseCheckExemptIncoterms() ([]string, error)`
  - `(s *Service) SetExpenseCheckExemptIncoterms(incoterms []string) ([]string, error)`
  - `(s *Service) PreviewStandardExpenseConditionRules() (models.StandardRulesPreview, error)`
  - `(s *Service) SeedStandardExpenseConditionRules() (models.StandardRulesSeedResult, error)`
  - `(s *Service) PreviewExpenseConditions(cargoCategory, incoterm string) (models.ShipmentExpenseChecklist, error)`
  - `(s *Service) GetShipmentExpenseChecklist(shipmentID string) (models.ShipmentExpenseChecklist, error)`
  - `(s *Service) BuildChecklists(shipments []models.Shipment) (map[string]models.ShipmentExpenseChecklist, error)`
  - `(s *Service) WaiveShipmentExpense(shipmentID, expenseTypeID, reason string) (models.ShipmentExpenseChecklist, error)`
  - `(s *Service) UnwaiveShipmentExpense(shipmentID, expenseTypeID string) (models.ShipmentExpenseChecklist, error)`

- [ ] **Step 1: Write failing tests in `backend/services/expenses/conditions_test.go`**

Test:
- `DeriveCargoCategory`: `Sea/LCL`, `SEA/lcl`, legacy `LCL/""` → `LCL`; `Sea/FCL` → `FCL`; `Air/Air Cargo`, `AIR/""`, `Courier/Courier`, `DHL/""` → `AIR`; `Sea/""` → `""` + `criteriaWarnings` in checklist; `Road/""` → `""` with no warning.
- `PreviewStandardExpenseConditionRules` & `SeedStandardExpenseConditionRules`: creates 4 `LCL *` + 4 `FCL *` + 3 `AIR *` + 3 `LCL EXW/FOB/FCA` + 3 `FCL EXW/FOB/FCA` + 3 `AIR EXW/FOB/FCA` rules when matching `expense_types` exist; reports missing names without creating types; idempotent on second call.
- Additive matching outcomes matching §1.2 (`LCL+CIF=4`, `LCL+EXW/FOB/FCA=5`, `FCL+CIF=4`, `FCL+EXW/FOB/FCA=5`, `AIR+CIF=3`, `AIR+EXW/FOB/FCA=4`, `LCL+CFR=4`, `DDP/DAP=0` with `exemptReason`).
- Recorded vs Missing vs Waived detection; `WaiveShipmentExpense` requires non-empty reason and refuses frozen shipments.
- `BuildChecklists` executes a constant number of queries regardless of shipment slice length (verified via query count or multi-shipment test).

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/expenses/... -run "TestDeriveCargoCategory|TestExpenseCondition|TestBuildChecklists" -v`
Expected: FAIL (undefined types/functions).

- [ ] **Step 3: Add condition/checklist/waiver models to `backend/models/expense.go` and implement `backend/services/expenses/conditions.go`**

Implement all exported methods with `s.sec.RequirePermission` checks, `transactions.WithinTx` + `s.audit.RecordTableAuditTx`, and batched `BuildChecklists` (3 queries total: active rules, grouped recorded expenses for target shipment IDs, active waivers for target shipment IDs).

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/expenses/... -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/models/expense.go backend/services/expenses/conditions.go backend/services/expenses/conditions_test.go
git commit -m "feat(expenses): add expense condition rules, standard preset, waivers, and checklist engine"
```

---

### Task 4: Backend Freeze Warning Integration (Shipment Wizard & Shipment Service)

**Files:**
- Modify: `backend/models/shipment_wizard.go:180-220`
- Modify: `backend/services/shipment_wizard/service.go:255-270, 350-450, 1746-1790, 2905-3020`
- Modify: `backend/services/shipment/service.go:176-189`
- Modify: `backend/app/bootstrap/bootstrap.go:183-192` (wire `expenses` checklist checker or shared helper into `shipment.Service` and `shipment_wizard.Service`)
- Test: `backend/services/shipment_wizard/wizard_test.go`
- Test: `backend/services/shipment/shipment_test.go`

**Interfaces:**
- Consumes: `expenses.Service.BuildChecklists` / `expenses.Service.GetShipmentExpenseChecklist`
- Produces:
  - `models.FreezeReadinessReport.MissingRequiredExpenses []string` (`json:"missingRequiredExpenses"`)
  - `models.FreezeReadinessReport.ExpenseCriteriaWarnings []string` (`json:"expenseCriteriaWarnings"`)
  - `models.ShipmentWizardState.ExpenseChecklist *models.ShipmentExpenseChecklist` (`json:"expenseChecklist,omitempty"`)
  - `shipment.ErrConfirmationRequired` + `(s *Service) FreezeWithConfirmation(id string, confirmIncomplete bool, reason string) (models.Shipment, error)` (and `Freeze(id string)` calling `FreezeWithConfirmation(id, false, "")`)

- [ ] **Step 1: Write failing tests in `wizard_test.go` and `shipment_test.go`**

In `backend/services/shipment_wizard/wizard_test.go`:
- Seed an `LCL` + `EXW` shipment with `EXPENSES_ENTRY` pinned to `COMPLETED`, and an active required rule for `Warehouse Charges-LCL` (unrecorded).
- Assert `GetFreezeReadiness` sets `RequiresOverride == true` and `MissingRequiredExpenses == ["Warehouse Charges-LCL"]`.
- Assert `FreezeShipment` with `ConfirmIncompleteFreeze: false` fails, and with `ConfirmIncompleteFreeze: true` succeeds and appends `"Warehouse Charges-LCL"` to `freeze_override_reason`.
- Assert `DDP` shipment freezes without warning (`RequiresOverride == false` for expenses).

In `backend/services/shipment/shipment_test.go`:
- Assert `svc.Freeze(id)` returns `*shipment.ErrConfirmationRequired` when required expenses are missing, and `svc.FreezeWithConfirmation(id, true, "approved")` succeeds and audits the override.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/shipment_wizard/... ./backend/services/shipment/... -v`
Expected: FAIL.

- [ ] **Step 3: Implement backend freeze readiness & confirmation wiring**

- Update `backend/models/shipment_wizard.go`.
- In `backend/services/shipment_wizard/service.go`: pass `ExpenseChecklist` into `buildFreezeReadiness(sh, reconciled, checklist)` so `RequiresOverride = len(PendingItems) > 0 || len(BlockedItems) > 0 || len(MissingRequiredExpenses) > 0 || len(ExpenseCriteriaWarnings) > 0`. Do NOT mutate `EXPENSES_ENTRY` activity status. On `FreezeShipment`, append missing expenses / criteria warnings to `overrideReason` and audit payload.
- In `backend/services/shipment/service.go`: define `ErrConfirmationRequired` (with `MissingRequiredExpenses []string` and `CriteriaWarnings []string`, marshaled cleanly in `main.go` `marshalWailsError` just like `AuthError` if needed, or structured error string/type) and `FreezeWithConfirmation(id string, confirmIncomplete bool, reason string)`. Wire `expSvc` (or a `ChecklistProvider` interface) in `bootstrap.go` and `NewService` / `SetChecklistProvider` so existing callers of `shipment.NewService` in tests remain source-compatible.
- Update `main.go` `marshalWailsError` so `shipment.ErrConfirmationRequired` serializes as JSON to the frontend!

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/shipment_wizard/... ./backend/services/shipment/... -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add main.go backend/app/bootstrap/bootstrap.go backend/models/shipment_wizard.go backend/services/shipment_wizard/service.go backend/services/shipment/service.go backend/services/shipment_wizard/wizard_test.go backend/services/shipment/shipment_test.go
git commit -m "feat(freeze): enforce missing-expense warning and confirmation on all freeze paths"
```

---

### Task 5: Wails Bindings & Frontend Service / Helper Wrappers

**Files:**
- Modify: `frontend/bindings/...` (generated via Wails v3)
- Create: `frontend/src/lib/expense-conditions.ts`
- Modify: `frontend/src/services/expense-service.ts`
- Modify: `frontend/src/services/shipment-invoice-service.ts`
- Modify: `frontend/src/services/shipment-wizard-service.ts`

- [ ] **Step 1: Regenerate Wails TypeScript bindings**

Run: `wails3 generate bindings -ts -d frontend/bindings` (or `wails3 task` equivalent in `Taskfile.yml`).
Verify new methods appear on `expenses/service.js`, `shipment/service.js`, and `models.js`.

- [ ] **Step 2: Create `frontend/src/lib/expense-conditions.ts` and update service wrappers**

- In `frontend/src/lib/expense-conditions.ts`: export `deriveCargoCategory(mode, type)` and `normalizeIncoterm(incoterm)` mirroring Go's `conditions.go` for display badges.
- In `frontend/src/services/expense-service.ts`: expose `listExpenseConditionRules`, `createExpenseConditionRule`, `updateExpenseConditionRule`, `deleteExpenseConditionRule`, `listExpenseCheckExemptIncoterms`, `setExpenseCheckExemptIncoterms`, `previewStandardExpenseConditionRules`, `seedStandardExpenseConditionRules`, `previewExpenseConditions`, `getShipmentExpenseChecklist`, `waiveShipmentExpense`, `unwaiveShipmentExpense`, `resolveExpenseTaxDefaults`.
- In `frontend/src/services/shipment-invoice-service.ts`: add `freezeWithConfirmation(id: string, confirmIncomplete: boolean, reason: string)`.
- In `frontend/src/services/shipment-wizard-service.ts`: re-export updated `FreezeReadinessReport` / `ShipmentWizardState`.

- [ ] **Step 3: Run frontend type-check**

Run: `cd frontend; npm run type-check`
Expected: PASS (0 errors).

- [ ] **Step 4: Commit**

```bash
git add frontend/bindings frontend/src/lib/expense-conditions.ts frontend/src/services/expense-service.ts frontend/src/services/shipment-invoice-service.ts frontend/src/services/shipment-wizard-service.ts
git commit -m "feat(frontend): regenerate Wails bindings and add expense condition/tax service methods"
```

---

### Task 6: Service Provider GSTIN UI & Tax Head Auto-Resolution Everywhere

**Files:**
- Modify: `frontend/src/components/master/ManageServiceProvidersDialog.tsx`
- Modify: `frontend/src/components/expenses/ExpenseCatalogAndLedgerTabs.tsx`
- Modify: `frontend/src/components/expenses/ExpenseLinesGrid.tsx`
- Modify: `frontend/src/pages/ExpensesPage.tsx`
- Modify: `frontend/src/components/shipment-wizard/StepDeliveryExpensesFreezePanels.tsx`
- Test: `frontend/src/components/expenses/ExpenseLinesGrid.test.tsx`
- Test: `frontend/src/pages/ShipmentWizard.test.tsx`

- [ ] **Step 1: Write failing frontend tests**

- In `frontend/src/components/expenses/ExpenseLinesGrid.test.tsx` (or new test): verify changing `ExpenseType` or `ServiceProvider` resolves `CGST+SGST` for intra-state GSTIN (`33`), `IGST` for inter-state GSTIN (`07`), and `0%` for `OVERSEAS`/`RCM`/`UNREGISTERED`.
- In `frontend/src/pages/ShipmentWizard.test.tsx`: verify Step 6 `+ Add Expense Bill` with company GSTIN `33...` and provider GSTIN `07...` populates `IGST` (not `unknown` CGST+SGST).

- [ ] **Step 2: Run Vitest to verify they fail**

Run: `cd frontend; npm test -- src/components/expenses/ExpenseLinesGrid.test.tsx src/pages/ShipmentWizard.test.tsx`
Expected: FAIL.

- [ ] **Step 3: Update Service Provider dialogs (`ManageServiceProvidersDialog.tsx` & `ExpenseCatalogAndLedgerTabs.tsx`)**

- Add `gstTreatment` dropdown (`AUTO`, `UNREGISTERED`, `EXEMPT`, `OVERSEAS`, `RCM`).
- Validate GSTIN format + check digit inline (`validateGstinCheckDigit`).
- When GSTIN is present: derive `State` via `stateFromGstin(gstin)` and make State read-only; show live badge (`Intra-State · CGST + SGST` vs `Inter-State · IGST` vs treatment badge).
- When GSTIN is blank: allow only for `UNREGISTERED` / `OVERSEAS` and render `State` as a dropdown of canonical Indian state names.

- [ ] **Step 4: Unify `resolveProviderTaxRates` across `ExpensesPage.tsx`, `ExpenseLinesGrid.tsx`, and `StepDeliveryExpensesFreezePanels.tsx`**

- Replace hardcoded `'unknown'` in `StepExpensesPanel` (`StepDeliveryExpensesFreezePanels.tsx`) using `useCompany().currentCompany` and selected provider.
- Update `ExpenseLinesGrid.tsx` to accept `selectedProvider` + `company` (or `resolveRates` callback) so line-level type selection uses `resolveProviderTaxRates`.
- In `ExpensesPage.tsx`: re-resolve Auto (%) lines on provider change (keeping Manual GST lines untouched); add non-blocking mismatch toast/warning on save when line tax heads contradict provider supply type; show one-time banner if active company has neither GSTIN nor state.

- [ ] **Step 5: Run tests & type-check**

Run: `cd frontend; npm run type-check; npm test -- src/components/expenses/ExpenseLinesGrid.test.tsx src/pages/ShipmentWizard.test.tsx`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add frontend/src/components/master/ManageServiceProvidersDialog.tsx frontend/src/components/expenses/ExpenseCatalogAndLedgerTabs.tsx frontend/src/components/expenses/ExpenseLinesGrid.tsx frontend/src/pages/ExpensesPage.tsx frontend/src/components/shipment-wizard/StepDeliveryExpensesFreezePanels.tsx frontend/src/components/expenses/ExpenseLinesGrid.test.tsx frontend/src/pages/ShipmentWizard.test.tsx
git commit -m "feat(gst): unify GSTIN-based CGST/SGST/IGST resolution and provider state derivation"
```

---

### Task 7: Expense Conditions Tab, Auto-Populate Bill Entry, Checklist Cards, and Freeze Warning Dialogs

**Files:**
- Create: `frontend/src/components/expenses/ExpenseConditionsTab.tsx`
- Create: `frontend/src/components/expenses/ShipmentExpenseChecklistCard.tsx`
- Modify: `frontend/src/pages/ExpensesPage.tsx`
- Modify: `frontend/src/components/shipment-wizard/StepDeliveryExpensesFreezePanels.tsx`
- Modify: `frontend/src/pages/ShipmentsPage.tsx`
- Create: `frontend/src/components/expenses/ExpenseConditionsTab.test.tsx`
- Modify: `frontend/src/pages/ShipmentWizard.test.tsx`
- Modify: `frontend/src/pages/ShipmentsInvoices.test.tsx`

- [ ] **Step 1: Write failing UI tests**

- `ExpenseConditionsTab.test.tsx`: renders rules grouped by `LCL / FCL / AIR / *`, tests Add/Edit/Delete rule, Test bar (`PreviewExpenseConditions`), and Load Standard Rules preview/confirm.
- `ShipmentWizard.test.tsx`: Step 6 displays `ShipmentExpenseChecklistCard` with Waive/Undo, auto-populates missing lines in Add Expense Bill, and Step 7 freeze warning lists `missingRequiredExpenses`.
- `ShipmentsInvoices.test.tsx`: `ShipmentsPage` Freeze button catches `ErrConfirmationRequired`, opens confirmation dialog listing missing expenses, and retries with `freezeWithConfirmation(id, true, reason)` on **Freeze anyway**.

- [ ] **Step 2: Run Vitest to verify they fail**

Run: `cd frontend; npm test -- src/components/expenses/ExpenseConditionsTab.test.tsx src/pages/ShipmentWizard.test.tsx src/pages/ShipmentsInvoices.test.tsx`
Expected: FAIL.

- [ ] **Step 3: Implement `ExpenseConditionsTab.tsx` & wire into `ExpensesPage.tsx`**

- Grouped rules table (`LCL`, `FCL`, `AIR`, `*`), flagging inactive/deleted expense types.
- Add/Edit Rule modal with Category (`*`, `AIR`, `FCL`, `LCL`), Incoterm (`*` + `options.incoterms`), Expense Type picker (filtered by category suffix first, with "Show all" toggle), Default Provider, Required switch, Sort Order.
- Exempt Incoterms chip editor (`DDP`, `DAP`), **Load Standard Rules** preview/confirm dialog, **Test** bar, and Shipment Data Check counter.

- [ ] **Step 4: Implement `ShipmentExpenseChecklistCard.tsx` & Auto-Populate in Bill Entry**

- `ShipmentExpenseChecklistCard`: shows Expected / Recorded / Missing / Waived badges, Waive (reason modal) / Undo buttons, plus exempt or criteria-warning banners. Embed in `ExpensesPage` (when `shipmentFilter` is set), `StepExpensesPanel` (Wizard Step 6), and `ShipmentsPage` (Shipment Detail).
- Auto-populate in Single Invoice, Batch ("Build bills from missing expenses" grouped by `defaultServiceProviderId`), and Wizard Step 6:
  - On new bill when shipment + provider are selected and draft is untouched, prefill missing items where `defaultServiceProviderId === selectedProviderId || !defaultServiceProviderId`.
  - Tag prefilled lines `Suggested` (`isSuggested: true` on `DraftLine`) with empty amount; `"Load missing expected lines"` button appends only missing types not already in draft.
  - On save, filter out unused `Suggested` lines left at `0` (if at least one positive line remains) and show toast `"N unused suggested line(s) removed"`.

- [ ] **Step 5: Implement Freeze Warning Dialogs on `StepFreezePanel` & `ShipmentsPage.tsx`**

- `StepFreezePanel`: render `missingRequiredExpenses` & `expenseCriteriaWarnings` in Pending Items and the `AlertDialog` warning.
- `ShipmentsPage`: call `shipmentService.freezeWithConfirmation(sh.id, false, '')`; if it throws `ErrConfirmationRequired`, open the confirmation `AlertDialog` showing `SHP-... (LCL · EXW) is missing required expenses: ...` with **Cancel — record expenses** and **Freeze anyway** (optional reason).

- [ ] **Step 6: Run full backend & frontend verification suite**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/...`
Run: `cd frontend; npm run type-check; npm test; npm run build`
Expected: ALL PASS with 0 errors.

- [ ] **Step 7: Commit**

```bash
git add frontend/src/components/expenses/ExpenseConditionsTab.tsx frontend/src/components/expenses/ShipmentExpenseChecklistCard.tsx frontend/src/pages/ExpensesPage.tsx frontend/src/components/shipment-wizard/StepDeliveryExpensesFreezePanels.tsx frontend/src/pages/ShipmentsPage.tsx frontend/src/components/expenses/ExpenseConditionsTab.test.tsx frontend/src/pages/ShipmentWizard.test.tsx frontend/src/pages/ShipmentsInvoices.test.tsx
git commit -m "feat(ui): add Expense Conditions tab, auto-populate bills, checklists, and freeze confirmation dialogs"
```
