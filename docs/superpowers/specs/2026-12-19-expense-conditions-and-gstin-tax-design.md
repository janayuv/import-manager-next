# Design: Expense Condition Rules & Service Provider GSTIN Tax Resolution

**Date:** 2026-12-19
**Status:** Draft v3.1. It includes the code review (v2) and the user's decisions from 2026-12-19 18:33 and 19:02. All open questions are answered; ready for approval.
**Earlier versions:** `…-design.v1-original.md` (first draft), `…-design.v2-review.md` (review notes [R1]–[R10]).

---

## 1. Intent

Import shipments incur different local and freight charges depending on the **cargo category** (AIR / FCL / LCL) and the **incoterm** (mostly CIF and EXW). Today:

1. `expense_types` is a flat catalog with no link to cargo category or incoterm.
2. When entering expense bills (Single Invoice, Multi-Provider Batch, Shipment Wizard Step 6), operators must remember every applicable head themselves.
3. Nothing checks for missing expenses before a shipment is frozen. On top of that, `ShipmentsPage` → `shipment.Service.Freeze` → `repo.SetFrozen` skips every readiness check.
4. CGST+SGST vs IGST is resolved only in `ExpensesPage`. Wizard Step 6 hardcodes `supplyType="unknown"`: every head shows its default CGST/SGST 9%/9% whatever the provider's state. `ImportBulkCSV` copies expense-type defaults with no supply-type adaptation.

### 1.1 User decisions (2026-12-19)

| Topic | Decision |
|---|---|
| Rule dimensions | Keep it simple: **Cargo Category + Incoterm**, matching how expense types are already named (`…-LCL`, `…-FCL`, `…-Air`). No separate Mode × Type × Incoterm grid. |
| Cargo categories | `LCL`, `FCL`, `AIR`. **Courier and DHL shipments count as `AIR`.** |
| Main incoterms | `CIF` and `EXW`. |
| Freight (EXW, **FOB, FCA**) | The importer pays main freight under these incoterms. FCL and LCL freight goes to **`Freight & Transport - Import SEA`**; Air freight goes to **`Freight & Transport - Import Air`**. |
| DDP / DAP | Rare. **No expenses are expected**: no checklist and no freeze warning. |
| Missing expenses at freeze | **Warn and require confirmation**, never hard-block. |
| Bill entry | Auto-populate the expected lines. |
| GST | CGST + SGST or IGST decided by the **service provider GSTIN vs company GSTIN**, for every head including freight. The expense type gives the total rate (e.g. 18%); the GSTIN decides the split: same state → 9% + 9%, other state → IGST 18%. |

### 1.2 Resulting expectations (standard preset)

| Shipment | Expected expense heads |
|---|---|
| LCL + CIF | Clearing & Forwarding LCL, LCL Charges, Transport Charges-LCL, Warehouse Charges-LCL |
| LCL + EXW / FOB / FCA | the 4 above + **Freight & Transport - Import SEA** |
| FCL + CIF | CFS Charges-FCL, Clearing & Forwarding FCL, Transport Charges-FCL, Warehouse Charges-FCL |
| FCL + EXW / FOB / FCA | the 4 above + **Freight & Transport - Import SEA** |
| AIR (incl. Courier/DHL) + CIF | Clearing&Forwarding-Air, Transport Charges-Air, Warehouse Charges-Air |
| AIR (incl. Courier/DHL) + EXW / FOB / FCA | the 3 above + **Freight & Transport - Import Air** |
| Any category + DDP / DAP | none |

Other incoterms (CFR, CPT, CIP) get the category's local charges (`*` rules) but no freight, because the seller pays main freight. The user can add more rules in the Conditions tab.

Example tax heads, with company GSTIN 33 (Tamil Nadu): **MANTHRA SHIPPING** (GSTIN `33…`) → CGST 9% + SGST 9%. **CU Global Logistics Private Limited** (GSTIN `07…`, Delhi) → IGST 18%.

---

## 2. Goals & Non-Goals

### Goals
1. **Expense Conditions catalog** in the Expenses module: rules of (Cargo Category | `*`) × (Incoterm | `*`) → Expense Type, with optional default Service Provider, Required/Optional, sort order, and active flag.
2. **Additive matching:** all matching rules apply. Incoterm-specific rules (EXW freight) stack on top of the category's base rules, de-duplicated per expense type.
3. **No-expense incoterms:** a configurable list, `DDP` and `DAP` by default. For those incoterms the checklist is empty and freeze never warns about expenses.
4. **Auto-populate** expected, not-yet-recorded lines when entering a bill.
5. **Missing-expenses checklist** on Wizard Step 6, Shipment Detail and the Expenses ledger (when filtered by shipment), plus a **warn-and-confirm** at freeze on **every** freeze path, enforced in the backend.
6. **Per-shipment Waive** ("Not applicable", reason required) so a known exception stops warning. Example: direct delivery with no warehouse charge, or a DHL shipment without a transport bill.
7. **GSTIN-driven tax heads:** intra-state → CGST + SGST, inter-state → IGST, using one resolver for Single, Batch, Paste Lines, Wizard Step 6 and CSV import.

### Non-Goals
- Hard-blocking freeze.
- Creating zero-amount or placeholder expense invoices in the DB.
- Changing `tally_expense_type_mappings`.
- Recalculating already-saved invoices when provider data changes.
- Posting RCM liability / ITC (the `RCM` / `OVERSEAS` treatments only zero-rate the bill line and show a badge).
- Creating new expense types automatically. The preset links **existing** types by name.

---

## 3. Approach

The design uses a separate rules table keyed by **Cargo Category + Incoterm**, because the user's expense types are already split by category. Rejected alternatives:
- Columns on `expense_types`: these can't express incoterm-specific additions such as EXW freight.
- A full Mode × Type × Incoterm matrix: more setup than needed, and the shipment data is not consistent enough to rely on (see 4.1).

---

## 4. Detailed Design

### 4.1 Cargo category & incoterm derivation (`backend/services/expenses/conditions.go`)

Shipment data is inconsistent. The option lists use `Sea`/`Air`/`Courier` + `FCL`/`LCL`/`Air Cargo`/`Courier`/`Breakbulk`, AI extraction writes `SEA`/`AIR`, and older rows (and the Tally mapping tests) keep `LCL`/`FCL` in `shipment_mode`. So all matching goes through one function:

```go
// DeriveCargoCategory returns "LCL", "FCL", "AIR" or "" (unknown).
func DeriveCargoCategory(mode, shipmentType string) string
```
Rules, checked in this order on trimmed, upper-cased values:
1. type or mode contains `LCL` → `LCL`
2. type or mode contains `FCL` → `FCL`
3. mode is `AIR` or `COURIER`, or type is `AIR CARGO` or `COURIER`, or either contains `DHL` → `AIR`
4. otherwise `""` (e.g. Sea with a blank type, Road, Rail, Breakbulk)

`NormalizeIncoterm(s)`: take the first token, upper-cased (`"CIF Chennai"` → `CIF`).

The same pair of functions is mirrored in TS (`frontend/src/lib/expense-conditions.ts`) only for display. The checklist itself always comes from the backend.

The shipment header shows the result, e.g. **Expense profile: LCL · CIF**. When the category is `""` it shows: *"Set Shipment Type (LCL/FCL) to check expected expenses."*

### 4.2 Database: migration `0035_expense_conditions_and_provider_gst.sql`

1. **`expense_condition_rules`**
   - `id TEXT PRIMARY KEY` (`ECR-…`)
   - `cargo_category TEXT NOT NULL DEFAULT '*' CHECK (cargo_category IN ('*','AIR','FCL','LCL'))`
   - `incoterm TEXT NOT NULL DEFAULT '*' COLLATE NOCASE CHECK (incoterm <> '')`: `*` or a code from `options.incoterms`, stored upper-case
   - `expense_type_id TEXT NOT NULL REFERENCES expense_types(id)`
   - `default_service_provider_id TEXT REFERENCES service_providers(id)` (nullable)
   - `is_required INTEGER NOT NULL DEFAULT 1 CHECK (is_required IN (0,1))`
   - `sort_order INTEGER NOT NULL DEFAULT 100`
   - `is_active INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0,1))`
   - `remarks TEXT NOT NULL DEFAULT ''`, `created_at`, `updated_at`, `deleted_at`, `deleted_by`
   - `CREATE UNIQUE INDEX idx_ecr_active_unique ON expense_condition_rules(cargo_category, incoterm, expense_type_id) WHERE deleted_at IS NULL;`

2. **`expense_check_exempt_incoterms`** (the no-expense incoterms)
   - `incoterm TEXT PRIMARY KEY COLLATE NOCASE`, `created_at`, `created_by`
   - The migration seeds `DDP` and `DAP`. This is safe because no existing test reads this table.

3. **`shipment_expense_waivers`**
   - `id TEXT PRIMARY KEY` (`SEW-…`), `shipment_id TEXT NOT NULL REFERENCES shipments(id)`, `expense_type_id TEXT NOT NULL REFERENCES expense_types(id)`, `reason TEXT NOT NULL`, `waived_by TEXT NOT NULL`, `created_at`, `deleted_at`, `deleted_by`
   - `CREATE UNIQUE INDEX idx_sew_active ON shipment_expense_waivers(shipment_id, expense_type_id) WHERE deleted_at IS NULL;`

4. **`service_providers`**
   - `ALTER TABLE service_providers ADD COLUMN gst_treatment TEXT NOT NULL DEFAULT 'AUTO' CHECK (gst_treatment IN ('AUTO','UNREGISTERED','EXEMPT','OVERSEAS','RCM'));`
   - **Normalize `state` from the GSTIN prefix** for every provider with a 15-character GSTIN, not only blank ones: `UPDATE … SET state = CASE substr(gstin,1,2) WHEN '33' THEN 'Tamil Nadu' WHEN '07' THEN 'Delhi' … END WHERE length(gstin)=15 AND substr(gstin,1,2) IN (…known codes…);` (full 01–38 / 97 / 99 map). Current data holds free-text values that would break the state-name fallback: `Tamilnadu` instead of `Tamil Nadu`, and the district `South West Delhi` instead of the state `Delhi`. Record the old values in the audit log before overwriting.
   - There is **no** provider default GST rate. Rates always come from the expense type, because some heads are legitimately 0% (pure-agent reimbursements).

5. **Integrity & audit test**
   - `ParentChildRegistry` (`backend/database/integrity/dependency_guard.go`): rules → `expense_types`, `service_providers`; waivers → `shipments`, `expense_types`. Add matching `BEFORE DELETE` triggers per `0013_foreign_key_delete_protection.sql`.
   - `migrations_audit_test.go`: `CurrentVersion` 34 → **35**, table count 189 → **192**.

### 4.3 Matching & checklist (`conditions.go`)

For a shipment:
1. `cat = DeriveCargoCategory(mode, type)`, `inc = NormalizeIncoterm(incoterm)`.
2. If `inc` is in `expense_check_exempt_incoterms`, return an empty checklist with `exemptReason = "DDP — no expenses expected"`.
3. If `cat == ""`:
   - Sea shipment (mode contains `SEA`): empty items, plus `criteriaWarnings = ["Shipment Type (LCL/FCL) not set — expected expenses can't be checked"]`. This counts as a freeze warning (4.5), so bad data is never silently skipped.
   - Road / Rail / Breakbulk / anything else: only `*`-category rules apply, and there is no warning.
4. Active rules match where `(rule.cargo_category = '*' OR = cat) AND (rule.incoterm = '*' OR = inc)`. Skip rules whose expense type is soft-deleted or inactive; the Conditions tab flags those rules.
5. Merge by `expense_type_id`: `isRequired = any`; the more specific rule (fewest `*`, then lowest `sort_order`) supplies the default provider and sort order.
6. Status per item:
   - `WAIVED` if an active waiver exists
   - else `RECORDED` if there are active `expenses` rows (`deleted_at IS NULL`) for the shipment with that type (also return count and summed `total_amount_paise`)
   - else `MISSING`

**Models** (`backend/models/expense.go`):
- `ExpenseConditionRule` / `ExpenseConditionRuleInput`
- `ShipmentExpenseChecklistItem` with `expenseTypeId`, `expenseTypeName`, `isRequired`, `sortOrder`, `defaultServiceProviderId/Name`, `status` (`RECORDED|MISSING|WAIVED`), `waiveReason`, `recordedInvoiceCount`, `recordedAmountPaise`
- `ShipmentExpenseChecklist` with `shipmentId`, `cargoCategory`, `incoterm`, `exemptReason`, `criteriaWarnings`, `items`, `requiredMissing`, `missingRequiredNames`, `isComplete`

**Performance:** `BuildChecklists(shipments)` runs one query for rules, one grouped query for recorded `(shipment_id, expense_type_id)` pairs, and one for waivers. List views use it; never run one checklist query per row.

### 4.4 Standard preset: "Load Standard Rules"

`SeedStandardExpenseConditionRules()` creates the rules below, linking **existing** expense types by name (case-insensitive, trimmed). It never creates expense types. It first returns a **preview**: rules to create, rules already present, and names not found. The user confirms. Running it twice adds nothing.

| Category | Incoterm | Expense type (exact names from the current catalog) |
|---|---|---|
| LCL | * | Clearing & Forwarding LCL · LCL Charges · Transport Charges-LCL · Warehouse Charges-LCL |
| FCL | * | CFS Charges-FCL · Clearing & Forwarding FCL · Transport Charges-FCL · Warehouse Charges-FCL |
| AIR | * | Clearing&Forwarding-Air · Transport Charges-Air · Warehouse Charges-Air |
| LCL | EXW, FOB, FCA (one rule each) | Freight & Transport - Import SEA |
| FCL | EXW, FOB, FCA (one rule each) | Freight & Transport - Import SEA |
| AIR | EXW, FOB, FCA (one rule each) | Freight & Transport - Import Air |

All preset rules are **Required**. The user can switch any to Optional (for example, Warehouse Charges-Air for courier shipments).

### 4.5 Freeze warning on every path (backend-enforced)

- **Wizard** (`shipment_wizard/service.go`): `buildFreezeReadiness` receives the checklist and fills a new `FreezeReadinessReport.MissingRequiredExpenses []string` and `ExpenseCriteriaWarnings []string`. Then `RequiresOverride = pending || blocked || len(MissingRequiredExpenses) > 0 || len(ExpenseCriteriaWarnings) > 0`.
  - **Do not** change the `EXPENSES_ENTRY` activity status. Statuses are persisted and user-pinnable (`is_status_pinned`), so a pinned COMPLETED would hide the warning.
  - Also add `ExpenseChecklist` to `ShipmentWizardState` for Step 6/7.
- **Shipments page:** `shipment.Service.Freeze` currently calls `repo.SetFrozen` with no checks. Change it to `Freeze(id string, confirmIncomplete bool, reason string)`, or route it through `shipment_wizard.FreezeShipment`. Without confirmation, it returns a typed `ErrConfirmationRequired{MissingRequiredExpenses, CriteriaWarnings}`. The UI catches that error, shows the dialog, and retries with confirmation.
- **Dialog text:** "**SHP-104 (LCL · EXW)** is missing required expenses: Warehouse Charges-LCL, Freight & Transport - Import SEA." Buttons: **Cancel — record expenses** / **Freeze anyway** (optional reason).
- **On confirm:** append the missing list to `freeze_override_reason` and the audit payload.
- **DDP / DAP** shipments, and shipments with all required items recorded or waived, freeze with no expense warning.

### 4.6 Service RPCs (`backend/services/expenses/`)

| RPC | Permission |
|---|---|
| `ListExpenseConditionRules()` | read |
| `Create/UpdateExpenseConditionRule(…)`, `DeleteExpenseConditionRule(id)` | write / delete |
| `PreviewStandardExpenseConditionRules()` / `SeedStandardExpenseConditionRules()` | read / write |
| `List/SetExpenseCheckExemptIncoterms([]string)` | read / write |
| `PreviewExpenseConditions(cargoCategory, incoterm)`: Test bar, uses the real matcher | read |
| `GetShipmentExpenseChecklist(shipmentID)` | read |
| `WaiveShipmentExpense(shipmentID, expenseTypeID, reason)` / `UnwaiveShipmentExpense(…)` (audited; refused when frozen) | write |
| `ResolveExpenseTaxDefaults(serviceProviderID, expenseTypeIDs)`: canonical GST resolver for the UI | read |

### 4.7 GSTIN-based CGST / SGST / IGST

1. **Provider treatment** (`gst_treatment`):
   - `AUTO` (default): compare the provider GSTIN's first 2 digits with the active company GSTIN's (fall back to state names). Same → `intra` (CGST + SGST). Different → `inter` (IGST). Neither available → `unknown` (expense-type defaults) plus an amber hint: "Provider GSTIN missing — check tax heads".
   - `UNREGISTERED`, `EXEMPT` → 0% on the line.
   - `OVERSEAS` (foreign agent, e.g. EXW freight billed from abroad) → 0%, with the badge "Import of service — IGST under RCM".
   - `RCM` (e.g. GTA transporter) → 0%, with the badge "RCM applicable".
2. **Company GSTIN source:** `expenses.Service` has no company dependency today. Read `gstin`/`state` from the per-company `company_profile` table in the same DB, or inject a `CompanyTaxIdentity` interface backed by `company.Service.GetActiveCompany()`. Decide once and use it everywhere.
3. **One resolver:** Go `tax_resolver.go`, used by `ImportBulkCSV` and `ResolveExpenseTaxDefaults`, with a TS mirror in `expense-calculator.ts` for instant UI feedback. One shared fixture `testdata/gst_resolution_cases.json` runs in both `go test` and Vitest.
4. **Fix existing split bugs** in `adaptExpenseTypeRatesForSupply` (TS) and the new Go helper:
   - An expense type with both C/S and IGST defaults (e.g. 900/900/1800) currently passes through unchanged, and the backend rejects the save ("cannot combine CGST/SGST and IGST"). Fix: `inter` → IGST = max(IGST, C+S), C = S = 0; `intra` → C = S = total/2, IGST = 0.
   - An odd IGST bp (1801) splits to 900/901, and the backend rejects it ("CGST and SGST rates must match"). Fix: validate in `Create/UpdateExpenseType` that CGST = SGST and that IGST is even.
5. **Use the resolver everywhere:** ExpensesPage Single + Batch + Paste Lines, `ExpenseLinesGrid` on type change, **Wizard Step 6** (replace `supplyType="unknown"` with company GSTIN + selected provider), and `ImportBulkCSV` when the CSV tax columns are blank.
6. **Non-blocking mismatch warning** on save when a line's tax heads contradict the provider's supply type (e.g. IGST from a Tamil Nadu provider). It never blocks, because SEZ and place-of-supply exceptions exist.
7. **Provider CRUD:** validate GSTIN format (`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`) and the check digit. (Checked: the existing `07AAJCC7180M1Z5` and `33ANGPK4730Q1ZP` both pass.) When a GSTIN is present, State is **derived and read-only**, taken from the prefix. Without a GSTIN, State is a **dropdown of canonical state names**, not free text. A blank GSTIN is allowed only for `UNREGISTERED` / `OVERSEAS`.
8. **State-name fallback** (only used when a GSTIN is missing): compare canonical names, after a normalization that drops spaces and case, so `Tamilnadu` = `Tamil Nadu`.
9. **Company GSTIN must be set.** If the active company profile has no GSTIN or state, every bill falls back to `unknown`. The bill dialog then shows a one-time banner: "Set company GSTIN in Company Profile to auto-select CGST/SGST vs IGST". (Confirmed 2026-12-19: the Inzi Controls India company profile has its GSTIN set with state code 33, Tamil Nadu. The banner is only a safety net.)

### 4.8 Frontend

1. **Expenses → new "Expense Conditions" tab** (`components/expenses/ExpenseConditionsTab.tsx`)
   - A simple grid grouped by category (LCL / FCL / AIR / All) with columns Incoterm, Expense Type, Default Provider, Required, Active, plus Add/Edit/Delete. The form has 2 dropdowns (Category: All/AIR/FCL/LCL; Incoterm: All + `options.incoterms`) and an Expense Type picker. The picker filters by the chosen category suffix by default (e.g. LCL shows `…LCL` types first), with "show all".
   - **No-expense incoterms** chips (default DDP, DAP).
   - **Load Standard Rules** button → preview dialog (4.4).
   - **Test** bar: pick Category + Incoterm → shows the exact expected list (`PreviewExpenseConditions`).
   - **Shipment data check**: counts of shipments whose category can't be derived (Sea without LCL/FCL), with a link to fix them.
2. **Bill entry** (Single Invoice, Batch, Wizard Step 6 "Add Expense Bill")
   - Show a status strip above the lines: "**LCL · EXW** — Recorded: 2 · Missing: 3 · Waived: 0", with green and amber chips.
   - On a **new** bill, once shipment + provider are chosen and nothing has been typed, pre-fill **missing** items whose rule default provider equals the selected provider **or is empty** (so a CHA bill doesn't get the transporter's lines). After that, the **"Load missing expected lines"** button only appends, skipping types already in the draft, because the DB allows one active line per invoice + type.
   - Pre-filled lines are tagged "Suggested", with the amount empty and focused. On save, suggested lines left at 0 are removed automatically with a toast ("2 unused suggested lines removed").
   - **Batch:** "Build bills from missing expenses" groups missing items by default provider into one bill card each.
3. **Checklist card** (Wizard Step 6, Shipment Detail, Expenses ledger filtered by shipment): Expected / Recorded / Missing / Waived, with **Waive** (reason) / **Undo** on each row. It shows "DDP — no expenses expected" or the criteria warning when applicable.
4. **Freeze dialogs** (Wizard Step 7 and ShipmentsPage): list the missing names and criteria warnings, then Cancel / Freeze anyway.
5. **Service Provider dialog:** State derived from GSTIN and read-only (a dropdown when there is no GSTIN); a GSTIN check-digit error shown inline; a live badge next to GSTIN (`Intra-State · CGST + SGST` / `Inter-State · IGST` / treatment badge); a GST Treatment dropdown (Auto, Unregistered, Exempt, Overseas, Reverse charge).
6. **Bill lines:** when the provider changes on an unsaved bill, re-resolve the tax heads on all Auto (%) lines, freight lines included. Manual GST lines keep their values.

---

## 5. Left to the builder
Styling within existing shadcn/ui conventions; Wails binding regeneration; exact toast and label wording beyond what is specified here.

## 6. Verification

**Go:** `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/...`
- Migration 35 / 192 tables; delete protection for the new FKs; DDP/DAP seeded.
- `DeriveCargoCategory`: `Sea/LCL`, `SEA/lcl`, legacy `LCL/""` → LCL; `Sea/FCL` → FCL; `Air/Air Cargo`, `AIR/""`, `Courier/Courier`, `DHL` → AIR; `Sea/""` → "" + criteria warning; `Road/""` → "" with no warning.
- Preset outcomes match the table in 1.2 (LCL+CIF = 4, LCL+EXW/FOB/FCA = 5, FCL+CIF = 4, FCL+EXW/FOB/FCA = 5, AIR+CIF = 3, AIR+EXW/FOB/FCA = 4, LCL+CFR = 4, DDP/DAP = 0). Preset is idempotent and reports missing names without creating types.
- Recorded / missing / waived detection; waive refused on frozen shipments.
- Freeze: missing required → `RequiresOverride`, even with `EXPENSES_ENTRY` pinned COMPLETED; `shipment.Service.Freeze` without confirmation → `ErrConfirmationRequired`; with confirmation → frozen + reason contains the list; DDP → no warning.
- `BuildChecklists` runs a constant number of queries.
- GST fixture: 33 vs 33 → C+S (MANTHRA SHIPPING case); 33 vs 07 → IGST 18% (CU Global case, freight head included); `Tamilnadu` vs `Tamil Nadu` with no GSTIN → intra; state migration rewrites `South West Delhi` → `Delhi` for GSTIN 07…; 900/900/1800 type; odd bp rejected; OVERSEAS/RCM/UNREGISTERED → 0%; CSV import with blank tax columns.

**Frontend:** `npm run type-check`, `npm test`, `npm run build`
- GST fixture in Vitest; Step 6 shows IGST for an out-of-state provider.
- Conditions tab CRUD, preset preview, Test bar.
- Auto-populate filtered by provider; unused suggested lines dropped on save.
- Freeze dialogs on Step 7 and ShipmentsPage.

---

## 7. Review log & remaining questions

Decisions from the v2 review that are kept here: backend-enforced freeze confirmation; readiness field instead of mutating `EXPENSES_ENTRY`; per-shipment waive; single GST resolver with the split-bug fixes; no provider default rate; `OVERSEAS`/`RCM` treatments; GSTIN validation + state backfill; preset links existing types only; batched checklists; provider-filtered auto-populate.

Changed by the user's decisions: the 3-dimension Mode × Type × Incoterm rules are replaced by **Cargo Category + Incoterm**; DDP/DAP become no-expense incoterms; Courier/DHL map to AIR; EXW freight heads are fixed as above.

Answered 2026-12-19 19:02:
1. **FOB / FCA** expect freight, like EXW. Added to the preset (§1.2, §4.4).
2. **Freight GST** follows the provider GSTIN like every other head: 18% total, split CGST 9% + SGST 9% for Tamil Nadu providers, IGST 18% for other states (§4.7).
3. From the provider screenshots: State is stored as free text with inconsistent values, so it becomes GSTIN-derived and read-only, plus a migration to normalize it (§4.2 item 4, §4.7 items 7–8).

4. The company GSTIN (state code 33) is confirmed as set in the company profile (§4.7 item 9).

No open questions remain.
