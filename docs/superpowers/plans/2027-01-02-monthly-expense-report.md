# Monthly Expense Report Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use `superpowers:subagent-driven-development` (recommended) or `superpowers:executing-plans` to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a dedicated Monthly Expense Report module (`/reports/monthly-expenses`) with a multi-month `Analysis` summary + chart and dynamic per-vendor breakdown views, backed by SQLCipher integer-paise accounting and exportable to a multi-sheet Excel (`.xlsx`) workbook matching the company's monthly logistics expense report format.

**Architecture:** Extend the existing `backend/services/reports.Service` (which already owns `MonthlyImportReport`, `PartPeriodAnalysis`, `LandedCostReport`, RBAC, `audit.Service`, and company-switch `SetDB`) with a new `monthly_expenses.go` aggregation & persistence layer backed by migration `0046_monthly_expense_report.sql`. Build a dedicated React page (`MonthlyExpenseReportPage.tsx`) following the `MonthlyImportReportPage` layout pattern, plus a formula-driven `exceljs` multi-sheet workbook exporter (`monthly-expense-export.ts`). Core import `shipments` and `expense_invoices` schemas remain untouched; optional per-month `Sales`, `Analysis` remarks, and `Export Clearance` entries live in lightweight report-scoped tables (Option A) and degrade cleanly to empty/zero when unused.

**Tech Stack:** Go 1.26, Wails v3 (`wails3 generate bindings`), SQLCipher SQLite (migrations `0001`–`0046`), React 19, TypeScript 5.8, Tailwind CSS v4, Radix UI / shadcn components, Recharts, ExcelJS (`exceljs`), Go `testing`, Vitest + Testing Library.

---

## Specification & Design Decisions (Self-Contained Context for Reviewers)

### 1. Target Output Structure (Reconciled from Reference Sample Workbook)

The reference workbook consists of an **`Analysis`** summary sheet plus **per-vendor breakdown sheets** (e.g., `CUGlobal`, `Manthra`, `DP World`, `Tee em`, `Movemax`, `Ergos`, `J-Ark`) whose totals tie out to the rupee against the active month column on `Analysis`:

1. **`Analysis` Sheet:**
   - **Chart block (`A1:D16`):** Multi-month clustered column/bar chart comparing monthly spend across the rolling window (e.g., `Aug-26`, `Sep-26`, `Oct-26`, `Nov-26`).
   - **Summary Table (Row 18+):**
     - Header: `Ledger` | `<Month-3>` | `<Month-2>` | `<Month-1>` | `<Selected Month>` (formatted `MMM-YY`) | `Remarks`
     - **8 Fixed Ledger Rows** (+ conditional `Other / Unmapped` safety row if any expense type is unmapped so no rupee is ever silently dropped):
       1. `AIR Freight`
       2. `SEA Freight`
       3. `Clearing Charges`
       4. `Liner Charges`
       5. `CFS Charges`
       6. `Warehouse Charges`
       7. `Transportation`
       8. `Export Clearance`
     - **Total Row:** `=SUM(...)` across all ledger rows per month.
     - **Sales Row (Optional):** User-entered monthly sales value (if any); omitted/blank/zero if not entered.
     - **`% of Sales` Row:** `=IF(Sales>0, Total/Sales, 0)` formatted `0.0%` (displays `—` in UI when Sales is 0).
     - **Remarks Column (Optional):** Per-ledger commentary for the selected month (e.g., reason for air freight spike or R&D export sample details).

2. **Dynamic Per-Vendor Breakdown Sheets (One Sheet per Active Provider in Selected Month):**
   - Instead of hardcoding vendor names (`Manthra`, `Movemax`, etc.), generate one sheet/tab per provider that has at least one bill (or optional Export entry) in the selected month, ordered by total spend descending (or configurable sort).
   - **Shipment-level rows:** Grouped per `(Shipment, Billing Invoice/Row)` showing:
     - `Supplier` (foreign supplier name from `suppliers.supplier_name`, or short/display name)
     - `Invoice No` (shipment commercial invoice number from `shipments.invoice_number`, formatted as text `@`)
     - `Material` (resolved via `shipments.report_description` -> distinct `items.item_description` -> `shipments.goods_category`)
     - `Type` / `Container / Type` (formatted as `AIR`, `LCL`, `20 FT`, `40 FT`, `40 FTx2`, `40 FTx3`, `40 FTx4`, etc. from `shipments` + `shipment_containers`)
     - **Adaptive Charge Columns:** Only the ledger charge columns that this provider actually billed in the selected month (in canonical order: `Freight Value`, `Liner Charges`, `CFS Charges`, `Warehouse Charges`, `Trans Total`, `CHA Total`, `Other`), plus `Line Total` (`=SUM(...)`) whenever the provider has 2+ charge columns. Single-charge providers (like CFS/Warehouse/Air-only forwarders) show a clean 5–6 column layout matching `DP World`, `Tee em`, `CUGlobal`, `Ergos`, and `J-Ark`; multi-charge CHAs/forwarders show multi-column layouts matching `Manthra` and `Movemax`.
     - **Totals Row:** Live `=SUM(...)` formulas per numeric column.
   - **Optional `Export Shipments` Sub-Table:** If optional Export Clearance entries exist for a provider (e.g., `Movemax`) in the selected month, append an `Export Shipments` section below a blank spacer row (`Supplier`, `Invoice No`, `Material`, `Type = Export`, `Forwarder`, `Freight Value`, plus `Total` formula), matching `Movemax` rows 18–26 in the sample. If an export forwarder has no import bills that month, render a dedicated sheet for that forwarder (or `Export Clearance` if forwarder is blank).

### 2. Core Accounting & Grouping Decisions (Defaults + User Controls)

| Dimension | Default | User Toggle / Config | Rationale |
|---|---|---|---|
| **Amount Basis** | `gross` (Invoice Total incl. GST) | `gross` / `basic` (ex-GST) / `net` (after TDS) | Sample amounts (`₹2,950`, `₹11,800`, `₹16,520`, `₹20,650`, `₹29,500`) are exact `× 1.18` GST-inclusive figures; toggle supports Finance/Costing views needing Basic or Net. |
| **Month Date Basis** | `invoice_date` (`expense_invoices.invoice_date`) | `invoice_date` / `delivery_date` (shipment arrival/delivery) | Sample `Nov-26` contains Aug–Oct shipments (`CNF-2608-04`, `ICKO-CHEN260918`) billed in November; invoice date is standard accounting cut-off. |
| **Provider Attribution (CHA Reimbursements)** | `billing_party` (`COALESCE(NULLIF(clearing_agent_id,''), service_provider_id)`) | `billing_party` / `service_provider` | Matches sample: CHA-disbursed CFS & Liner charges appear on `Manthra`'s sheet (`₹270,231` CFS, `₹22,456` Liner) while direct bills appear on `DP World` / `CUGlobal`. Guarantees every line appears on **exactly one** provider sheet (no double counting). |
| **Rolling Trend Window** | `4` months ending in selected month | `3` / `4` / `6` / `12` months | Matches sample's 4-month comparison (`Aug-26` to `Nov-26`). |
| **Ledger Classification** | Persisted `monthly_expense_ledger_mappings` + deterministic keyword fallback | Editable "Ledger Mapping" dialog in UI | Supports all 13 standard `expense_types` from `conditions.go` plus arbitrary custom company `expense_types`. Unmapped types fall into `OTHER` (never dropped). |
| **Optional Sales / Remarks / Export Clearance** | Empty / `0` by default (Option A) | Optional collapsible/drawer inputs per `(year, month)` | Keeps core import tables untouched; zero friction when users only want automated import expense reporting, yet supports full sample parity when entered. |

### 3. Global Constraints

- **Integer-Paise Accounting:** Store and aggregate all monetary values in `int64` paise (`1 INR = 100 paise`). Never use `float64` for SQL sums or Go aggregation. Convert to rupees only at UI formatting or Excel cell writing.
- **No Silent Data Loss:** For every selected month, `SUM(all provider import sheet totals) + SUM(export clearance entries) == Analysis Selected Month Total` (in exact paise).
- **Soft-Delete & Active Filtering:** Always filter `e.deleted_at IS NULL AND ei.deleted_at IS NULL` and exclude soft-deleted export entries (`deleted_at IS NULL`).
- **RBAC & Read-Only Guard:** All read RPCs require `security.PermDataRead` and MUST be allowlisted in `readonly_guard_dev.go`. All write RPCs require `security.PermDataWrite`, MUST write `audit_logs`, and MUST NOT be in `readonly_guard_dev.go`.
- **Migration Invariants:** `TestReconciledAuthoritativeTableInventory` in `backend/database/migrations/migrations_audit_test.go` asserts exact `CurrentVersion` and exact `len(tables)`; migration `0046` adds 3 tables (`45 -> 46`, `206 -> 209` tables) and must include FK delete-protection triggers mirroring `0013` / `0035`.
- **Company Isolation:** All new tables live in the per-company SQLCipher database and respect `reports.Service.SetDB(newDB)` on company switch.

### 4. Review Focus (High-Risk Failure Modes Pinned by Tests)

1. **Unmapped custom `expense_types` silently disappearing:** A user creates a custom expense type (e.g. `"Port Handling Misc"`) not matching any keyword. *Expected:* It maps to `OTHER` ("Other / Unmapped"), appears on both the provider sheet and `Analysis` (when non-zero), triggers an on-screen mapping hint badge, and preserves `SUM(providers) == Analysis Total`. *(Pinned in Task 3 & Task 4 tests.)*
2. **CHA reimbursement double-counting or orphaned bills:** An `expense_invoice` has `is_paid_by_clearing_agent = 1`, `clearing_agent_id = 'SP-CHA'`, and `service_provider_id = 'SP-CFS'`. *Expected:* Under `billing_party`, it appears ONLY on `SP-CHA`'s sheet; under `service_provider`, it appears ONLY on `SP-CFS`'s sheet — never both, and never omitted if `clearing_agent_id` is empty. *(Pinned in Task 4 tests.)*
3. **Excel worksheet naming restrictions & collisions:** Provider names longer than 31 characters, containing forbidden characters (`\ / ? * [ ] :`), trailing whitespace (like `"Tee em "` in the sample), or colliding case-insensitively after truncation (e.g., `"Global Freight Logistics India Pvt Ltd"` vs `"Global Freight Logistics India LLP"`). *Expected:* Deterministic sanitization + collision suffixing (`_2`, `_3`) capped at 31 chars, with `Analysis` cross-sheet formulas quoting the exact sanitized sheet name (`'Sheet Name'!Cell`). *(Pinned in Task 7 tests.)*
4. **Zero / missing Sales division-by-zero:** When no Sales figure is entered for a month (`salesPaise == 0`). *Expected:* Backend returns `expensePctOfSales: null` (or `0` with `hasSales: false`), UI shows `—`, and Excel writes `=IF(E28>0,E27/E28,0)` (never `#DIV/0!` or `NaN`). *(Pinned in Task 4 & Task 7 tests.)*
5. **Paise-to-rupee rounding drift in Excel totals:** Multiple lines with `.40` paise can cause `SUM(rounded rupees)` to differ by ₹1–₹2 from `ROUND(SUM(paise)/100)`. *Expected:* Write exact numeric values (`paise / 100`, 2 decimals) into Excel cells formatted with `#,##0` so Excel's `=SUM(...)` formulas compute exact sums before display rounding, matching backend paise totals identically. *(Pinned in Task 7 tests.)*

---

## File Structure Map

### Backend (Go + SQLCipher)
- **Create:** `backend/database/migrations/sql/0046_monthly_expense_report.sql` — 3 tables (`monthly_expense_ledger_mappings`, `monthly_expense_period_meta`, `monthly_expense_export_entries`), indexes, and delete-protection trigger on `expense_types`.
- **Modify:** `backend/database/migrations/migrations_audit_test.go` — update `CurrentVersion` (`45 -> 46`), table count (`206 -> 209`), and add `TestMigration0046_MonthlyExpenseReportSchema`.
- **Create:** `backend/models/monthly_expense_report.go` — request/response structs, ledger key constants, provider sheet models, period meta & export entry DTOs.
- **Create:** `backend/services/reports/monthly_expenses.go` — `GetMonthlyExpenseReport`, ledger classification/fallback engine, container-type formatter, material resolver, and persistence CRUD methods.
- **Create:** `backend/services/reports/monthly_expenses_test.go` — comprehensive unit + SQLite integration tests covering all aggregation modes, CHA attribution, multi-month window, reconciliation invariants, RBAC, and CRUD.
- **Modify:** `readonly_guard_dev.go` — allowlist `GetMonthlyExpenseReport` and `ListMonthlyExpenseLedgerMappings` under `// Reports Service`.
- **Modify:** `readonly_guard_test.go` — verify read RPCs allowed and write RPCs blocked in read-only mode (if explicit per-method assertions exist; otherwise verify existing dynamic test passes).

### Frontend (React + TypeScript + ExcelJS)
- **Regenerate:** `frontend/bindings/...` via `wails3 generate bindings -f '' -clean=true -ts ./...`.
- **Modify:** `frontend/src/services/expense-service.ts` — add typed methods on `reportsService` for Monthly Expense Report APIs and re-export model types.
- **Create:** `frontend/src/lib/monthly-expense-export.ts` — ExcelJS workbook builder (`buildMonthlyExpenseWorkbook`, `exportMonthlyExpenseExcel`, sheet-name sanitizer, formula builder, optional chart PNG embedding).
- **Create:** `frontend/src/lib/monthly-expense-export.test.ts` — Vitest suite verifying sheet names, cross-sheet formulas, `IF` zero-sales guard, adaptive columns, Export Shipments sub-table, and reconciliation.
- **Create:** `frontend/src/pages/MonthlyExpenseReportPage.tsx` — month/window/basis selectors, KPI cards, `Analysis` tab (Recharts bar chart + multi-month matrix + inline optional Sales/Remarks editor), dynamic Provider tabs, optional Export Clearance drawer/modal, and Ledger Mapping dialog.
- **Create:** `frontend/src/pages/MonthlyExpenseReport.test.tsx` — Vitest + RTL tests for rendering, toggles, mapping dialog, optional inputs, and Excel export trigger.
- **Modify:** `frontend/src/App.tsx` — add lazy-loaded route `/reports/monthly-expenses` guarded by `RequirePermission permission="data.read"`.
- **Modify:** `frontend/src/components/layout/nav-config.ts` — add `Monthly Expense Report` item under `Expenses & Reports`.
- **Modify:** `frontend/src/components/layout/AppShell.test.tsx` — add navigation test verifying `Monthly Expense Report` links to `/reports/monthly-expenses`.

---

## Implementation Tasks

### Task 1: Database Migration `0046_monthly_expense_report.sql`

**Files:**
- Create: `backend/database/migrations/sql/0046_monthly_expense_report.sql`
- Modify: `backend/database/migrations/migrations_audit_test.go:20-65` (and append new migration test)

**Interfaces:**
- Produces SQL tables:
  - `monthly_expense_ledger_mappings (expense_type_id TEXT PRIMARY KEY REFERENCES expense_types(id), ledger_key TEXT NOT NULL CHECK (ledger_key IN ('AIR_FREIGHT','SEA_FREIGHT','CLEARING','LINER','CFS','WAREHOUSE','TRANSPORTATION','EXPORT_CLEARANCE','OTHER')), updated_at TEXT NOT NULL, updated_by TEXT NOT NULL)`
  - `monthly_expense_period_meta (year INTEGER NOT NULL, month INTEGER NOT NULL CHECK (month BETWEEN 1 AND 12), sales_paise INTEGER NOT NULL DEFAULT 0, remarks_json TEXT NOT NULL DEFAULT '{}', updated_at TEXT NOT NULL, updated_by TEXT NOT NULL, PRIMARY KEY (year, month))`
  - `monthly_expense_export_entries (id TEXT PRIMARY KEY, year INTEGER NOT NULL, month INTEGER NOT NULL CHECK (month BETWEEN 1 AND 12), supplier_name TEXT NOT NULL DEFAULT '', invoice_no TEXT NOT NULL DEFAULT '', material TEXT NOT NULL DEFAULT '', forwarder_name TEXT NOT NULL DEFAULT '', amount_paise INTEGER NOT NULL DEFAULT 0, remarks TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL, updated_by TEXT NOT NULL, deleted_at TEXT, deleted_by TEXT)`
  - Delete-protection trigger `trg_prevent_delete_expense_type_with_ledger_mapping` on `expense_types`.

- [ ] **Step 1: Write the failing migration test in `backend/database/migrations/migrations_audit_test.go`**

Add `TestMigration0046_MonthlyExpenseReportSchema(t *testing.T)` verifying:
- `migrations.Run` reaches version `46`.
- `monthly_expense_ledger_mappings` rejects an invalid `ledger_key` (`'INVALID'`) via `CHECK` constraint.
- `monthly_expense_period_meta` rejects `month = 13` via `CHECK` constraint.
- Deleting an `expense_types` row referenced by `monthly_expense_ledger_mappings` aborts with `'FOREIGN KEY RESTRICTION'`.
Also update `TestReconciledAuthoritativeTableInventory` expected version from `45` to `46` and table count from `206` to `209`.

- [ ] **Step 2: Run migration tests to verify failure**

Run: `go test -tags "json1 sqlite_fts5 sqlite_foreign_keys" ./backend/database/migrations/... -run "TestReconciledAuthoritativeTableInventory|TestMigration0046" -v`
Expected: FAIL (`expected 46 applied migrations, got 45`).

- [ ] **Step 3: Create `backend/database/migrations/sql/0046_monthly_expense_report.sql`**

Create the 3 tables above with `IF NOT EXISTS`, indexes:
- `CREATE INDEX IF NOT EXISTS idx_meee_period_active ON monthly_expense_export_entries(year, month) WHERE deleted_at IS NULL;`
- `CREATE INDEX IF NOT EXISTS idx_melm_ledger_key ON monthly_expense_ledger_mappings(ledger_key);`
And add `trg_prevent_delete_expense_type_with_ledger_mapping` mirroring the `0035` trigger pattern.

- [ ] **Step 4: Run migration tests to verify pass**

Run: `go test -tags "json1 sqlite_fts5 sqlite_foreign_keys" ./backend/database/migrations/... -v`
Expected: PASS (all migration audit and runner tests green).

- [ ] **Step 5: Commit**

```bash
git add backend/database/migrations/sql/0046_monthly_expense_report.sql backend/database/migrations/migrations_audit_test.go
git commit -m "feat(db): add migration 0046 for monthly expense report tables"
```

---

### Task 2: Go Domain Models (`backend/models/monthly_expense_report.go`)

**Files:**
- Create: `backend/models/monthly_expense_report.go`

**Interfaces:**
- Produces exported Go constants & structs in package `models`:
  - Ledger key constants:
    - `ExpenseLedgerAirFreight = "AIR_FREIGHT"`
    - `ExpenseLedgerSeaFreight = "SEA_FREIGHT"`
    - `ExpenseLedgerClearing = "CLEARING"`
    - `ExpenseLedgerLiner = "LINER"`
    - `ExpenseLedgerCFS = "CFS"`
    - `ExpenseLedgerWarehouse = "WAREHOUSE"`
    - `ExpenseLedgerTransportation = "TRANSPORTATION"`
    - `ExpenseLedgerExportClearance = "EXPORT_CLEARANCE"`
    - `ExpenseLedgerOther = "OTHER"`
  - `MonthlyExpenseReportRequest`: `Year int`, `Month int`, `MonthsCount int` (default 4, clamped 1..12), `AmountBasis string` (`"gross"|"basic"|"net"`, default `"gross"`), `DateBasis string` (`"invoice_date"|"delivery_date"`, default `"invoice_date"`), `AttributionMode string` (`"billing_party"|"service_provider"`, default `"billing_party"`).
  - `MonthlyExpensePeriodCol`: `Year int`, `Month int`, `Key string` (`"YYYY-MM"`), `Label string` (`"Nov-26"`), `SalesPaise int64`, `TotalPaise int64`, `HasSales bool`, `ExpensePctOfSales *float64`.
  - `MonthlyExpenseAnalysisRow`: `LedgerKey string`, `LedgerLabel string`, `ValuesByMonth map[string]int64` (keyed by `"YYYY-MM"`), `SelectedMonthPaise int64`, `Remark string`.
  - `MonthlyExpenseProviderRow`: `ShipmentID string`, `SupplierName string`, `InvoiceNo string`, `Material string`, `CargoType string`, `ForwarderName string`, `ChargesByLedger map[string]int64`, `LineTotalPaise int64`, `Remarks string`, `ExpenseInvoiceNos []string`.
  - `MonthlyExpenseExportEntry`: `ID string`, `Year int`, `Month int`, `SupplierName string`, `InvoiceNo string`, `Material string`, `ForwarderName string`, `AmountPaise int64`, `Remarks string`, `UpdatedAt string`.
  - `MonthlyExpenseProviderSheet`: `ProviderID string`, `ProviderName string`, `SheetName string`, `ActiveLedgers []string`, `Rows []MonthlyExpenseProviderRow`, `TotalsByLedger map[string]int64`, `ImportTotalPaise int64`, `ExportRows []MonthlyExpenseExportEntry`, `ExportTotalPaise int64`.
  - `MonthlyExpenseUnmappedType`: `ExpenseTypeID string`, `ExpenseTypeName string`, `LineCount int`, `TotalPaise int64`.
  - `MonthlyExpenseReport`: `Year int`, `Month int`, `MonthLabel string`, `MonthsCount int`, `AmountBasis string`, `DateBasis string`, `AttributionMode string`, `Periods []MonthlyExpensePeriodCol`, `AnalysisRows []MonthlyExpenseAnalysisRow`, `ProviderSheets []MonthlyExpenseProviderSheet`, `UnmappedTypes []MonthlyExpenseUnmappedType`, `SelectedMonthImportTotalPaise int64`, `SelectedMonthExportTotalPaise int64`, `SelectedMonthGrandTotalPaise int64`, `Reconciled bool`.
  - Persistence DTOs: `MonthlyExpenseLedgerMapping`, `SaveMonthlyExpenseLedgerMappingsRequest`, `SaveMonthlyExpensePeriodMetaRequest`, `MonthlyExpenseExportEntryInput`.

- [ ] **Step 1: Create `backend/models/monthly_expense_report.go` with exact struct definitions and JSON tags**

Ensure every slice field is initialized non-nil in constructors/services so JSON serialization always produces `[]` rather than `null`, and include helper `ValidMonthlyExpenseLedgerKeys() []string` and `MonthlyExpenseLedgerLabel(key string) string`.

- [ ] **Step 2: Verify compilation**

Run: `go test -tags "json1 sqlite_fts5 sqlite_foreign_keys" ./backend/models/...`
Expected: PASS (package builds cleanly).

- [ ] **Step 3: Commit**

```bash
git add backend/models/monthly_expense_report.go
git commit -m "feat(models): add monthly expense report models and ledger constants"
```

---

### Task 3: Ledger Classification, Container Type Formatter, & Material Resolution Helpers

**Files:**
- Create: `backend/services/reports/monthly_expenses.go` (initial helpers section)
- Create: `backend/services/reports/monthly_expenses_test.go`

**Interfaces:**
- Consumes: `models.ExpenseLedger*` constants (Task 2), `expenses.DeriveCargoCategory` (existing in `backend/services/expenses/conditions.go`).
- Produces (package `reports` internal helpers):
  - `resolveLedgerKey(expenseTypeID, expenseTypeName, shipmentMode, shipmentType string, explicitMap map[string]string) (ledgerKey string, isUnmapped bool)`
  - `formatShipmentCargoType(shipmentMode, shipmentType string, containerSizeTypes []string) string`
  - `computeRollingPeriods(year, month, monthsCount int) []periodBucket`

**Exact Classification Rules for `resolveLedgerKey`:**
1. If `explicitMap[expenseTypeID]` exists and is valid, return `(mapped, false)`.
2. Otherwise, normalize `name := strings.ToLower(strings.TrimSpace(expenseTypeName))` and `cargo := expenses.DeriveCargoCategory(shipmentMode, shipmentType)`:
   - Contains `"export"` -> `EXPORT_CLEARANCE`
   - Contains `"cfs"` -> `CFS`
   - Contains `"warehouse"` or `"storage"` or `"godown"` -> `WAREHOUSE`
   - Contains `"liner"` or `"lcl charges"` or `"do charge"` or `"delivery order"` or `"detention"` -> `LINER`
   - Contains `"freight"`:
     - If contains `"air"` or `cargo == "AIR"` -> `AIR_FREIGHT`
     - Else -> `SEA_FREIGHT`
   - Contains `"transport"` or `"cartage"` or `"haulage"` -> `TRANSPORTATION`
   - Contains `"clearing"` or `"cha"` or `"customs"` or `"forwarding"` -> `CLEARING`
   - Otherwise -> `(OTHER, true)` (flagged as unmapped!).
*(Note: checking `"freight"` before `"transport"` ensures `"Freight & Transport - Import SEA"` and `"Freight & Transport - Import Air"` from `conditions.go` classify as `SEA_FREIGHT` / `AIR_FREIGHT`, NOT `TRANSPORTATION`!)*

**Exact Rules for `formatShipmentCargoType`:**
1. If `expenses.DeriveCargoCategory(mode, shipType) == "AIR"` -> `"AIR"`.
2. If `len(containerSizeTypes) > 0`:
   - Normalize each size token (`"40FT"`/`"40FT_HC"`/`"40 FT"` -> `"40 FT"`, `"20FT"`/`"20 FT"` -> `"20 FT"`, `"45FT"` -> `"45 FT"`, `"LCL"` -> `"LCL"`).
   - Count occurrences per normalized token; format count `1` as `"40 FT"`, count `N > 1` as `"40 FTxN"` (e.g., `"40 FTx2"`, `"40 FTx4"`). Join distinct sizes sorted deterministically with `", "`.
3. Else if `DeriveCargoCategory == "LCL"` -> `"LCL"`.
4. Else fallback to trimmed `shipmentType` or `shipmentMode` or `"SEA"`.

- [ ] **Step 1: Write failing unit tests in `backend/services/reports/monthly_expenses_test.go`**

Write table-driven tests:
- `TestResolveLedgerKey_AllStandardAndCustomTypes`: tests all 13 standard expense types from `conditions.go` (including `"Freight & Transport - Import SEA"` -> `SEA_FREIGHT` and `"Freight & Transport - Import Air"` -> `AIR_FREIGHT`), `"Liner Charges"` -> `LINER`, `"Export Clearance"` -> `EXPORT_CLEARANCE`, explicit override taking priority over keyword, and unknown `"Port Handling Misc"` returning `(OTHER, true)`.
- `TestFormatShipmentCargoType`: tests AIR, LCL, single 20FT (`"20 FT"`), 2x 40FT (`"40 FTx2"`), 4x 40FT_HC (`"40 FTx4"`), mixed `["20FT", "40FT", "40FT"]` (`"20 FT, 40 FTx2"`), and empty containers fallback.
- `TestComputeRollingPeriods_YearBoundary`: tests `(2026, 2, 4)` -> `["2025-11", "2025-12", "2026-01", "2026-02"]` with labels `["Nov-25", "Dec-25", "Jan-26", "Feb-26"]`.

- [ ] **Step 2: Run tests to verify failure**

Run: `go test -tags "json1 sqlite_fts5 sqlite_foreign_keys" ./backend/services/reports/... -run "TestResolveLedgerKey|TestFormatShipmentCargoType|TestComputeRollingPeriods" -v`
Expected: FAIL (undefined helpers).

- [ ] **Step 3: Implement `resolveLedgerKey`, `formatShipmentCargoType`, and `computeRollingPeriods` in `backend/services/reports/monthly_expenses.go`**

- [ ] **Step 4: Run tests to verify pass**

Run: `go test -tags "json1 sqlite_fts5 sqlite_foreign_keys" ./backend/services/reports/... -run "TestResolveLedgerKey|TestFormatShipmentCargoType|TestComputeRollingPeriods" -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/services/reports/monthly_expenses.go backend/services/reports/monthly_expenses_test.go
git commit -m "feat(reports): add ledger classifier, cargo type formatter, and rolling period helpers"
```

---

### Task 4: Core `GetMonthlyExpenseReport` Aggregation Engine

**Files:**
- Modify: `backend/services/reports/monthly_expenses.go`
- Modify: `backend/services/reports/monthly_expenses_test.go`

**Interfaces:**
- Consumes: Task 1 tables, Task 2 models, Task 3 helpers, `reports.Service` (`s.db`, `s.sec`), existing `s.loadLatestSupplierReportDescriptions` / `s.loadDistinctItemDescriptionsByShipments` (in `monthly_imports.go`).
- Produces on `*reports.Service`:
  - `GetMonthlyExpenseReport(req models.MonthlyExpenseReportRequest) (models.MonthlyExpenseReport, error)`

**Query & Aggregation Specification:**
1. Require `security.PermDataRead`. Validate `Year` (`2000..2100`), `Month` (`1..12`), clamp `MonthsCount` (default `4`, valid `1..12`), validate `AmountBasis` (`gross`|`basic`|`net`), `DateBasis` (`invoice_date`|`delivery_date`), `AttributionMode` (`billing_party`|`service_provider`).
2. Compute rolling window `[windowStart, windowEnd]` covering `MonthsCount` calendar months ending in `(Year, Month)`.
3. Load `monthly_expense_ledger_mappings` into `explicitMap`.
4. Query active expense lines across the full rolling window:
   - Join `expenses e` -> `expense_invoices ei` (`ei.deleted_at IS NULL`) -> `shipments sh` -> `suppliers sup` -> `service_providers sp` (`e.service_provider_id`) -> `service_providers cha` (`ei.clearing_agent_id`) -> `expense_types et`.
   - Select exact integer-paise amount column based on `AmountBasis`:
     - `basic`: `COALESCE(NULLIF(e.amount_paise,0), CAST(ROUND(COALESCE(e.amount,0)*100) AS INTEGER), 0)`
     - `gross`: `COALESCE(NULLIF(e.total_amount_paise,0), CAST(ROUND(COALESCE(e.total_amount, e.amount, 0)*100) AS INTEGER), 0)`
     - `net`: `COALESCE(NULLIF(e.net_amount_paise,0), CAST(ROUND(COALESCE(e.total_amount, e.amount, 0)*100) AS INTEGER), 0)`
   - Bucket each row into `"YYYY-MM"`:
     - If `DateBasis == "invoice_date"`: `substr(e.invoice_date, 1, 7)` filtered to `[windowStart, windowEnd]`.
     - If `DateBasis == "delivery_date"`: resolve shipment arrival date using the same `resolveShipmentArrivalDate` helper from `monthly_imports.go` and filter to `[windowStart, windowEnd]`.
   - Attribute provider:
     - If `AttributionMode == "billing_party"` and `ei.is_paid_by_clearing_agent == 1` and `ei.clearing_agent_id != ""`: use `(cha.id, cha.name)`.
     - Otherwise: use `(sp.id, sp.name)`.
5. Load `monthly_expense_period_meta` for all periods in the rolling window (Sales + Remarks JSON).
6. Load `monthly_expense_export_entries` (`deleted_at IS NULL`) for all periods in the rolling window; add their `amount_paise` into `EXPORT_CLEARANCE` for their respective `"YYYY-MM"` period.
7. Build `AnalysisRows`: always include the 8 canonical ledgers in exact order; append `OTHER` row ONLY if any month in the window has `OTHER > 0`.
8. For the **selected month only**, build `ProviderSheets`:
   - Batch-load `shipment_containers` (`container_size_type`) and item descriptions for the distinct `shipment_id`s in the selected month (no N+1 queries!).
   - Group rows by `ProviderID`, then within each provider aggregate per `ShipmentID` (summing `ChargesByLedger[ledgerKey]`, merging `ExpenseInvoiceNos` and distinct non-empty `Remarks`, sorting rows by earliest `invoice_date` ASC then `invoice_number` ASC).
   - Attach selected-month `ExportRows` to the matching `ProviderSheet` (case-insensitive match on `forwarder_name == providerName`), or create a provider sheet for export-only forwarders (fallback sheet name `"Export Clearance"` if `forwarder_name == ""`).
   - Compute `ActiveLedgers` per provider sheet in canonical column order (only ledgers with non-zero total on that sheet).
   - Sort `ProviderSheets` by `(ImportTotalPaise + ExportTotalPaise)` DESC, then `ProviderName` ASC.
9. Verify reconciliation invariant:
   - `SelectedMonthImportTotalPaise + SelectedMonthExportTotalPaise == SelectedMonthGrandTotalPaise`
   - `Reconciled = (sum(provider sheets) == sum(analysis selected month))` (must always be `true`).
   - Compute `ExpensePctOfSales`: if `SalesPaise > 0`, `pct := (float64(TotalPaise) / float64(SalesPaise)) * 100.0` (pointer); else `nil` (`HasSales = false`).

- [ ] **Step 1: Write failing integration tests in `backend/services/reports/monthly_expenses_test.go`**

Seed an in-memory SQLCipher/SQLite DB (running full migrations `1..46`) with realistic multi-month data mirroring the reference sample (2 months, multiple providers including a CHA with `is_paid_by_clearing_agent = 1`, AIR + LCL + 40FTx2 FCL shipments, 1 unmapped custom expense type, 1 soft-deleted expense invoice, optional Sales = `49100956100` paise, and 1 optional Export Clearance entry for `Movemax`):
- `TestGetMonthlyExpenseReport_GrossBasicNetAndReconciliation`: verifies `gross`, `basic`, `net` totals, `Reconciled == true`, `SUM(provider sheets) == Analysis selected month total`, and soft-deleted rows excluded.
- `TestGetMonthlyExpenseReport_CHAAttributionModes`: verifies `billing_party` assigns CHA-reimbursed CFS/Liner to CHA sheet ONLY (no double counting), while `service_provider` assigns them to original vendor sheet ONLY.
- `TestGetMonthlyExpenseReport_UnmappedTypePreserved`: verifies custom unmapped expense type appears in `UnmappedTypes`, in `OTHER` row on `Analysis`, and preserves reconciliation.
- `TestGetMonthlyExpenseReport_ZeroSalesAndMultiMonthWindow`: verifies `ExpensePctOfSales == nil` when `Sales == 0`, non-nil percentage when `Sales > 0`, and rolling 4-month columns align accurately.
- `TestGetMonthlyExpenseReport_ExportEntriesMergedIntoForwarderSheet`: verifies Export entry for `Movemax` appears under `Movemax`'s `ExportRows` AND rolls into `Analysis` `EXPORT_CLEARANCE`, while an export-only forwarder gets its own sheet.

- [ ] **Step 2: Run tests to verify failure**

Run: `go test -tags "json1 sqlite_fts5 sqlite_foreign_keys" ./backend/services/reports/... -run "TestGetMonthlyExpenseReport" -v`
Expected: FAIL (`GetMonthlyExpenseReport` undefined).

- [ ] **Step 3: Implement `GetMonthlyExpenseReport` in `backend/services/reports/monthly_expenses.go`**

- [ ] **Step 4: Run tests to verify pass**

Run: `go test -tags "json1 sqlite_fts5 sqlite_foreign_keys" ./backend/services/reports/... -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/services/reports/monthly_expenses.go backend/services/reports/monthly_expenses_test.go
git commit -m "feat(reports): implement GetMonthlyExpenseReport aggregation engine"
```

---

### Task 5: Persistence CRUD RPCs, RBAC, Audit Logging, & Read-Only Guard

**Files:**
- Modify: `backend/services/reports/monthly_expenses.go`
- Modify: `backend/services/reports/monthly_expenses_test.go`
- Modify: `readonly_guard_dev.go:186-195`

**Interfaces:**
- Produces on `*reports.Service`:
  - `ListMonthlyExpenseLedgerMappings() ([]models.MonthlyExpenseLedgerMapping, error)` — requires `PermDataRead`; returns all active `expense_types` with their saved `ledgerKey` (or `""`) plus `autoLedgerKey` preview.
  - `SaveMonthlyExpenseLedgerMappings(req models.SaveMonthlyExpenseLedgerMappingsRequest) ([]models.MonthlyExpenseLedgerMapping, error)` — requires `PermDataWrite`; validates `ledgerKey`, upserts/clears mappings inside a single SQL transaction, writes `audit.Service` log.
  - `SaveMonthlyExpensePeriodMeta(req models.SaveMonthlyExpensePeriodMetaRequest) error` — requires `PermDataWrite`; validates `year`/`month`/`salesPaise >= 0`, upserts `monthly_expense_period_meta`, writes `audit.Service` log.
  - `UpsertMonthlyExpenseExportEntry(in models.MonthlyExpenseExportEntryInput) (models.MonthlyExpenseExportEntry, error)` — requires `PermDataWrite`; validates `year`/`month`/`amountPaise > 0`, inserts (UUID) or updates row, writes `audit.Service` log.
  - `DeleteMonthlyExpenseExportEntry(id string) error` — requires `PermDataWrite`; soft-deletes row (`deleted_at`, `deleted_by`), writes `audit.Service` log.

- [ ] **Step 1: Write failing tests in `backend/services/reports/monthly_expenses_test.go`**

Add tests:
- `TestMonthlyExpenseLedgerMappings_SaveAndOverrideReport`: saves explicit override for an expense type, confirms `GetMonthlyExpenseReport` reclassifies its spend immediately, confirms clearing a mapping reverts to auto-classification.
- `TestMonthlyExpensePeriodMeta_SaveSalesAndRemarks`: saves `salesPaise` and per-ledger remarks JSON, confirms `GetMonthlyExpenseReport` surfaces them and computes `ExpensePctOfSales`.
- `TestMonthlyExpenseExportEntries_CRUDAndSoftDelete`: creates, updates, and soft-deletes an export entry, confirming it disappears from `GetMonthlyExpenseReport` after delete and writes audit rows.
- `TestMonthlyExpenseReport_RBAC`: verifies read-only user cannot call `Save*`/`Upsert*`/`Delete*` (returns `AuthError`).

- [ ] **Step 2: Run tests to verify failure**

Run: `go test -tags "json1 sqlite_fts5 sqlite_foreign_keys" ./backend/services/reports/... -run "TestMonthlyExpense" -v`
Expected: FAIL (methods undefined).

- [ ] **Step 3: Implement the 5 persistence methods in `backend/services/reports/monthly_expenses.go`**

- [ ] **Step 4: Update `readonly_guard_dev.go`**

Under `// Reports Service`, add:
```go
"github.com/janayuv/import-manager-next/backend/services/reports.Service.GetMonthlyExpenseReport":          true,
"github.com/janayuv/import-manager-next/backend/services/reports.Service.ListMonthlyExpenseLedgerMappings": true,
```
Do **NOT** allowlist `SaveMonthlyExpenseLedgerMappings`, `SaveMonthlyExpensePeriodMeta`, `UpsertMonthlyExpenseExportEntry`, or `DeleteMonthlyExpenseExportEntry`.

- [ ] **Step 5: Run reports + root read-only guard tests**

Run: `go test -tags "json1 sqlite_fts5 sqlite_foreign_keys" ./backend/services/reports/... . -v`
Expected: PASS (including `TestReadOnlyGuardAllowListAndBlocking`).

- [ ] **Step 6: Commit**

```bash
git add backend/services/reports/monthly_expenses.go backend/services/reports/monthly_expenses_test.go readonly_guard_dev.go
git commit -m "feat(reports): add monthly expense persistence RPCs and readonly guard allowlist"
```

---

### Task 6: Wails TypeScript Bindings & Frontend Service Wrapper

**Files:**
- Regenerate: `frontend/bindings/github.com/janayuv/import-manager-next/backend/models/models.ts` and `.../backend/services/reports/service.ts`
- Modify: `frontend/src/services/expense-service.ts`

**Interfaces:**
- Consumes: Task 4 & Task 5 methods on `reports.Service`.
- Produces on `reportsService` in `frontend/src/services/expense-service.ts`:
  - `getMonthlyExpenseReport(req: MonthlyExpenseReportRequest): Promise<MonthlyExpenseReport>`
  - `listMonthlyExpenseLedgerMappings(): Promise<MonthlyExpenseLedgerMapping[]>`
  - `saveMonthlyExpenseLedgerMappings(req: SaveMonthlyExpenseLedgerMappingsRequest): Promise<MonthlyExpenseLedgerMapping[]>`
  - `saveMonthlyExpensePeriodMeta(req: SaveMonthlyExpensePeriodMetaRequest): Promise<void>`
  - `upsertMonthlyExpenseExportEntry(input: MonthlyExpenseExportEntryInput): Promise<MonthlyExpenseExportEntry>`
  - `deleteMonthlyExpenseExportEntry(id: string): Promise<void>`

- [ ] **Step 1: Regenerate Wails v3 TypeScript bindings**

Run: `wails3 generate bindings -f '' -clean=true -ts ./...`
Expected: Generates updated `frontend/bindings/...` with the 6 new methods on `reports/service.js` and new model interfaces in `models/models.js`.

- [ ] **Step 2: Export new types and add wrapper methods to `reportsService` in `frontend/src/services/expense-service.ts`**

Follow the exact existing pattern used for `getMonthlyImportReport` in `expense-service.ts` (null-coalescing arrays with `?? []`).

- [ ] **Step 3: Run frontend type-check**

Run: `npm --prefix frontend run type-check`
Expected: PASS (`0` TypeScript errors).

- [ ] **Step 4: Commit**

```bash
git add frontend/bindings frontend/src/services/expense-service.ts
git commit -m "feat(bindings): expose monthly expense report RPCs to frontend"
```

---

### Task 7: Multi-Sheet ExcelJS Exporter (`monthly-expense-export.ts`)

**Files:**
- Create: `frontend/src/lib/monthly-expense-export.ts`
- Create: `frontend/src/lib/monthly-expense-export.test.ts`

**Interfaces:**
- Consumes: `MonthlyExpenseReport` type from `@/services/expense-service`, `exceljs`.
- Produces:
  - `sanitizeExcelSheetName(raw: string, usedNames: Set<string>): string`
  - `buildMonthlyExpenseWorkbook(report: MonthlyExpenseReport, options?: { chartPngBase64?: string }): Promise<ExcelJS.Workbook>`
  - `exportMonthlyExpenseExcel(report: MonthlyExpenseReport, options?: { chartPngBase64?: string; filename?: string }): Promise<void>`

**Workbook Layout & Formula Specification:**
1. **Sheet 1: `Analysis`**
   - If `options.chartPngBase64` is provided, embed the rendered Recharts PNG image via `wb.addImage({ base64, extension: 'png' })` anchored at `A1:D16` (matching the reference workbook's chart position; if omitted, place a compact title banner in rows 1–2 and start the table cleanly so there is no awkward empty void).
   - Header Row (`row 18` when chart present, `row 4` otherwise): `Ledger` | period labels formatted as real Excel dates with `MMM-YY` number format (or labels) | `Remarks`.
   - Ledger Rows (8 canonical rows + conditional `Other / Unmapped`):
     - Prior months: exact numeric value (`paise / 100`), number format `#,##0`.
     - **Selected month column:** Live cross-sheet Excel formula summing the matching total cells across all provider sheets (e.g., `='Manthra'!F41+'DP World'!E12`, with cached `result: row.selectedMonthPaise / 100`), so opening in Excel recalculates live and lets Finance click-trace every number! (When no provider sheet has that ledger, write `0`.)
     - `Remarks` column: `row.remark` (text, wrapText enabled).
   - **Total Row:** `=SUM(B19:B26)` per month column (bold, top thin + bottom double border, fill `#D9E1F2`).
   - **Sales Row (always rendered for sample parity, value `0` or blank if `!hasSales`):** exact `salesPaise / 100`, `#,##0`.
   - **`% of Sales` Row:** `=IF(B28>0,B27/B28,0)` formatted `0.0%` (never `#DIV/0!`).
2. **Sheets 2..N: Per-Provider Breakdown Sheets**
   - Sheet name produced via `sanitizeExcelSheetName(provider.providerName, usedNames)` (strips `\ / ? * [ ] :`, trims whitespace, caps at 31 chars, deduplicates case-insensitively with `_2`, `_3`, avoids `"Analysis"`).
   - Columns: `Supplier`, `Invoice No` (text format `@`), `Material`, `Type`, plus only `provider.activeLedgers` columns (with ` (₹)` headers), plus `Line Total (₹)` (`=SUM(...)` across charge columns) if `activeLedgers.length >= 2`, plus `Remarks` if any row has remarks.
   - Numeric cells store exact `paise / 100` formatted `#,##0` (prevents rounding drift in `=SUM(...)`).
   - `TOTALS` row with `=SUM(col2:colN)` for each charge column and `Line Total`.
   - If `provider.exportRows.length > 0`: skip 1 blank row, add section heading `Export Shipments`, sub-table header (`Supplier`, `Invoice No`, `Material`, `Type`, `Forwarder`, `Freight Value`), export rows (`Type = "Export"`), and `Total` `=SUM(...)` row.
   - Apply print setup (A4 landscape, `fitToWidth: 1`, frozen header row, thin borders, `#1F4E78` navy header matching `monthly-import-export.ts`).

- [ ] **Step 1: Write failing Vitest unit tests in `frontend/src/lib/monthly-expense-export.test.ts`**

Test cases:
- `sanitizeExcelSheetName`: strips forbidden chars (`A/B:C*D?E[F]`), trims `"Tee em "` -> `"Tee em"`, truncates >31 chars, deduplicates case-insensitive collisions (`"DP World"` + `"dp world"` -> `"DP World"`, `"dp world_2"`), reserves `"Analysis"`.
- `buildMonthlyExpenseWorkbook`:
  - Creates `Analysis` + one sheet per provider with expected headers and row counts.
  - Verifies selected month cells on `Analysis` contain cross-sheet formulas referencing exact sanitized provider sheet total cells AND cached `result` equals `selectedMonthPaise / 100`.
  - Verifies `Total` row uses `=SUM(...)` and `% of Sales` uses `=IF(...>0,.../...,0)` (zero-sales safe).
  - Verifies `Export Shipments` sub-table renders below import rows on forwarder sheet and links into `Export Clearance` row on `Analysis`.
  - Verifies sub-rupee paise values (`10040`, `10040`) are written as `100.4` so Excel sums to `200.8` (displayed `201`) matching backend paise total `20080` (`₹201`).

- [ ] **Step 2: Run Vitest to verify failure**

Run: `npm --prefix frontend run test -- src/lib/monthly-expense-export.test.ts`
Expected: FAIL (module not found).

- [ ] **Step 3: Implement `frontend/src/lib/monthly-expense-export.ts`**

- [ ] **Step 4: Run Vitest to verify pass**

Run: `npm --prefix frontend run test -- src/lib/monthly-expense-export.test.ts`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add frontend/src/lib/monthly-expense-export.ts frontend/src/lib/monthly-expense-export.test.ts
git commit -m "feat(export): add multi-sheet monthly expense ExcelJS exporter"
```

---

### Task 8: Monthly Expense Report Page, Dialogs, Route, & Navigation

**Files:**
- Create: `frontend/src/pages/MonthlyExpenseReportPage.tsx`
- Create: `frontend/src/pages/MonthlyExpenseReport.test.tsx`
- Modify: `frontend/src/App.tsx` (add lazy import + `/reports/monthly-expenses` route)
- Modify: `frontend/src/components/layout/nav-config.ts` (add nav entry under `Expenses & Reports`)
- Modify: `frontend/src/components/layout/AppShell.test.tsx` (add nav link test)

**UI Design & Behavior:**
1. **Header & Controls Bar** (matching `MonthlyImportReportPage.tsx`):
   - Title: `Monthly Expense Report` + subtitle showing selected month label, active amount basis (`Gross incl. GST` / `Basic` / `Net`), and reconciliation badge (`Reconciled` green check).
   - Period selector: Prev/Next month chevrons + Month select + Year select (defaulting to previous calendar month, matching `MonthlyImportReportPage`).
   - Compact filter controls:
     - Rolling window (`3M` / `4M` default / `6M` / `12M`)
     - Amount Basis (`Gross (Incl. GST)` default / `Basic (Excl. GST)` / `Net Payable`)
     - Date Basis (`Expense Invoice Date` default / `Shipment Delivery Date`)
     - CHA Attribution (`By Billing Party (CHA)` default / `By Original Provider`)
   - Action buttons:
     - `Ledger Mapping` (opens mapping dialog; displays amber count badge if `report.unmappedTypes.length > 0`)
     - `Optional Inputs` (opens compact sheet/dialog for optional monthly `Sales`, per-ledger `Analysis` remarks, and optional `Export Clearance` rows — visible to `data.write` users; completely hidden/non-intrusive unless clicked)
     - `Export Excel (.xlsx)` (captures Recharts SVG -> PNG data URL cleanly if rendered, then calls `exportMonthlyExpenseExcel(report, { chartPngBase64 })`).
2. **KPI Summary Strip (4 Cards):**
   - Selected Month Total Spend (with MoM % delta vs previous month)
   - Import Expenses (`N` active providers)
   - Export Clearance (shows `₹0` / `Optional` if empty)
   - Expense % of Sales (shows `—` with subtle `"Add Sales"` link when Sales is not entered)
3. **Unmapped Expense Types Banner (Conditional):**
   - Shown ONLY when `report.unmappedTypes.length > 0`; lists unmapped types and offers one-click button to open the Ledger Mapping dialog.
4. **Tabbed Report Workspace:**
   - **Tab 1: `Analysis`**
     - Recharts `ResponsiveContainer` + `BarChart` comparing total monthly spend (and stacked or grouped toggle) across the rolling window, wrapped in a `ref` container for optional PNG capture on Excel export.
     - Multi-month Ledger Matrix table (`Ledger` | rolling months | `Remarks`), bold `Total`, `Sales`, and `% of Sales` rows.
   - **Tabs 2..N: Dynamic Per-Provider Tabs** (one tab per `providerSheet` with spend badge)
     - Shipment-level table showing `Supplier`, `Invoice No`, `Material`, `Type`, adaptive charge columns, `Line Total`, and `TOTALS` footer row.
     - Conditional `Export Shipments` table below if `providerSheet.exportRows.length > 0`.
5. **Dialogs (inside `MonthlyExpenseReportPage.tsx` or small co-located helper components if file exceeds ~600 lines):**
   - **Ledger Mapping Dialog:** Lists all `expense_types` showing Auto-Detected Ledger + Override Select (`Auto` or one of the 8 ledgers + `Other`), saves via `reportsService.saveMonthlyExpenseLedgerMappings`, refreshes report.
   - **Optional Monthly Inputs Dialog (Sales, Remarks & Export Clearance):** Two mini-tabs: (a) Monthly Sales (INR) + per-ledger Analysis Remarks, saved via `saveMonthlyExpensePeriodMeta`; (b) Optional Export Clearance entries table with inline Add/Edit/Delete (`upsertMonthlyExpenseExportEntry` / `deleteMonthlyExpenseExportEntry`).

- [ ] **Step 1: Write failing frontend tests**

Create `frontend/src/pages/MonthlyExpenseReport.test.tsx`:
- Renders `Analysis` tab with multi-month columns, 8 ledgers, totals, and `—` when `hasSales` is `false`.
- Switching `Amount Basis` to `basic` or `AttributionMode` to `service_provider` re-queries `reportsService.getMonthlyExpenseReport` with the updated parameters.
- Shows unmapped warning banner when `unmappedTypes` is non-empty and opens the Ledger Mapping dialog on click, saving via `saveMonthlyExpenseLedgerMappings`.
- Clicking a provider tab renders its shipment rows, adaptive columns, totals, and `Export Shipments` sub-table when present.
- Clicking `Export Excel (.xlsx)` invokes `exportMonthlyExpenseExcel`.

Add test to `frontend/src/components/layout/AppShell.test.tsx`:
- Verifies `Monthly Expense Report` link under `Expenses & Reports` points to `/reports/monthly-expenses`.

- [ ] **Step 2: Run Vitest to verify failure**

Run: `npm --prefix frontend run test -- src/pages/MonthlyExpenseReport.test.tsx src/components/layout/AppShell.test.tsx`
Expected: FAIL.

- [ ] **Step 3: Implement `MonthlyExpenseReportPage.tsx` and wire `App.tsx` + `nav-config.ts`**

- [ ] **Step 4: Run full verification suite**

Run:
1. `go test -tags "json1 sqlite_fts5 sqlite_foreign_keys" ./backend/database/migrations/... ./backend/services/reports/... .`
2. `npm --prefix frontend run type-check`
3. `npm --prefix frontend run test -- src/lib/monthly-expense-export.test.ts src/pages/MonthlyExpenseReport.test.tsx src/components/layout/AppShell.test.tsx`
4. `npm --prefix frontend run build`

Expected: All Go tests, TypeScript check, Vitest tests, and Vite production build PASS with zero errors.

- [ ] **Step 5: Commit**

```bash
git add frontend/src/pages/MonthlyExpenseReportPage.tsx frontend/src/pages/MonthlyExpenseReport.test.tsx frontend/src/App.tsx frontend/src/components/layout/nav-config.ts frontend/src/components/layout/AppShell.test.tsx
git commit -m "feat(ui): add Monthly Expense Report page, dialogs, and navigation"
```

---

## Claude Code Review Prompts & Architectural Trade-offs

When reviewing this plan with Claude Code, here are the highest-leverage design questions to stress-test:

1. **Excel Chart Strategy (`exceljs` PNG vs. Go `excelize` native OOXML chart):**
   - `exceljs` cannot generate native editable Excel `<c:barChart>` XML; Task 7 proposes embedding a high-DPI PNG of the Recharts bar chart at `A1:D16` (or omitting the chart image if headless/test).
   - *Alternative to consider:* Add `github.com/xuri/excelize/v2` on the Go backend to generate a **true native editable Excel bar chart** bound to `Analysis!A18:E27` (at the cost of a new Go dependency and moving `.xlsx` generation from frontend `exceljs` to Go, breaking symmetry with `monthly-import-export.ts` and `expense-export.ts`).
2. **Ledger Mapping Storage (`monthly_expense_ledger_mappings` table vs. column on `expense_types`):**
   - Keeping a separate `monthly_expense_ledger_mappings` table avoids altering `expense_types` CRUD/modals/CSV imports.
   - *Alternative to consider:* Adding a nullable `report_ledger_key` column directly to `expense_types` so users configure it right inside `ManageExpenseTypesDialog`.
3. **Row Granularity on Provider Sheets (Per-Shipment Aggregated vs. Per-Expense-Invoice):**
   - Notice in the sample's `Manthra` sheet, rows 23 & 24 both have `CNF-2608-04` (two separate transport/CHA bills for the same 40 FTx4 shipment, e.g., per container or partial delivery!).
   - *Important check:* Task 4 currently aggregates by `ShipmentID` per provider. If Finance wants **one row per `expense_invoice_id`** (matching `Manthra` rows 23–24 & 27–28 where split container deliveries created separate bills for the same `CNF-2608-04` shipment), grouping by `expense_invoice_id` (or offering a toggle) would preserve 1:1 traceability to vendor bills!
4. **Amount Basis Default (`gross` vs. `basic`):**
   - Confirm with Finance whether all 8 ledgers in the monthly report are GST-inclusive (`gross`) — e.g., Ocean/Air freight often has 5% GST or 0% exempt while CHA/CFS/Warehouse have 18% GST — or whether `basic` (ex-GST, matching `LandedCostReport` and P&L expense ledgers in Tally) is preferred for management reporting.
5. **Fiscal Year vs. Rolling 4-Month Window:**
   - Indian accounting runs April–March (FY). Should the window selector also include a quick `"FYTD (Apr–Selected)"` preset alongside `3M / 4M / 6M / 12M`?
