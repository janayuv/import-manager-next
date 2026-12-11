# Open Cover Insurance Intimation & Policy Tracking Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Implement per-shipment Open Cover marine insurance intimation, today's CBIC exchange rate INR valuation, 15-column `.xlsx` declaration export + `mailto:`/draft email workflow, manual Policy No. tracking, and 7-day overdue policy notifications across Shipments, Sidebar, and Dashboard.

**Architecture:** Add a dedicated `shipment_insurance_intimations` table (migration `0030`) and `open_cover_insurance_config` in `app_settings`, managed by a new Go `insurance.Service` wired into Wails `Runtime` and `dashboard.Service`. On the React frontend, add Open Cover settings on `SettingsPage`, an Insurance Intimation icon + dialog on every row of `ShipmentsPage` (using `ExcelJS` for the exact `Open Cover _ Declaration Format` export and `mailto:`/clipboard for sending), and surface 7-day overdue Policy No. alerts in Shipments, Sidebar, and Dashboard.

**Tech Stack:** Go 1.26 (`wails/v3`, `go-sqlcipher/v4`), SQLite/SQLCipher migrations, React 19, TypeScript, Tailwind CSS, Shadcn/Radix UI, ExcelJS, Vitest, Go `testing`.

**Spec:** [2026-12-11-open-cover-insurance-intimation-design.md](file:///d:/Import%20System/docs/superpowers/specs/2026-12-11-open-cover-insurance-intimation-design.md)

## Global Constraints

- Incoterms 2020 scope uses `valuation.GetIncotermRule(incoterm)` (`InsuranceIncluded == false` for Buyer Scope: `EXW`, `FCA`, `FAS`, `FOB`, `CFR`, `CPT`; `InsuranceIncluded == true` for Seller Scope: `CIF`, `CIP`, `DAP`, `DPU`, `DDP`).
- Manual decision (`APPLY` vs `NOT_REQUIRED`) is required per shipment; never auto-apply or block shipment freeze/delivery/edit.
- Policy No. entry must remain allowed even when `shipments.is_frozen == 1`.
- Exchange rate uses today's verified CBIC statutory rate via `cbic_rates.Service.GetEffectiveRate(currency, today)` (`1.0` for `INR`, manual override allowed with warning if missing — never silently save `0` for `APPLY`).
- Exact 15-column Excel worksheet name `"Open Cover _ Declaration Format"` with frozen row 1 and exact headers: `Sl No`, `Invoice No.`, `Invoice Date`, `Description of goods`, `Packaging`, `Invoice Value`, `invoice Value+10%`, `Final Sum Insured`, `Transit Mode`, `Location From`, `Location To`, `Port of Loading`, `Port of Discharge`, `Awb\Bl\LR\GR No`, `Awb\Bl\LR\GR Date`.
- Overdue notification triggers when `decision = 'APPLY'`, `email_sent_at != ''`, `policy_number == ''`, and elapsed days from `email_sent_at` to reference date `>= policyReminderDays` (default `7`).
- All frontend Wails binding imports must live strictly in `frontend/src/services/` and be wrapped with `wrapServiceBindings` (`bindings-boundary.test.ts`).
- All Go tests require `-tags "json1,sqlite_fts5,sqlite_foreign_keys"` (with `CGO_ENABLED=1`).

## Review Focus

1. **Missing today's CBIC rate vs INR base currency:** `GetForShipment` for `INR` resolves `rate = 1.0`, `cbicNotificationNo = "INR Base"`, `cbicRateMissing = false`; for foreign currency without a verified rate today, it sets `cbicRateMissing = true` and `SaveIntimation` rejects `APPLY` if `cbicExchangeRate <= 0`.
2. **7-day elapsed boundary & date formats:** `emailSentAt` stored as `YYYY-MM-DD` or RFC3339 triggers overdue at `>= 7` days (6 days = NOT overdue, 7 days = overdue), and recording `policyNumber` or switching to `NOT_REQUIRED` clears overdue immediately.
3. **Policy No. entry on frozen shipments:** `RecordPolicyNumber` succeeds when `shipments.is_frozen == 1` without touching `shipments` or triggering freeze guards.
4. **Incoterm normalization & manual override persistence:** Lowercase/whitespace incoterms (`" fob "`) map accurately, and manual overrides (`APPLY` on `CIF`, `NOT_REQUIRED` on `FOB`) persist on reload.
5. **ExcelJS 15-column fidelity:** `Invoice No.` with leading zeros/slashes (`0045/26-27`) stays text (`@`), column G uses `=ROUND(F2*1.1,2)`, and header text including `Awb\Bl\LR\GR No` matches character-for-character.

---

### Task 1: Database Migration `0030` & Insurance Domain Models

**Files:**
- Create: `backend/database/migrations/sql/0030_open_cover_insurance.sql`
- Modify: `backend/database/migrations/migrations_audit_test.go:25-60`
- Create: `backend/models/insurance.go`

**Interfaces:**
- Produces SQL table `shipment_insurance_intimations`
- Produces Go types in package `models`:
  - Constants: `InsuranceDecisionPending`, `InsuranceDecisionApply`, `InsuranceDecisionNotRequired`, `InsuranceStatusPendingDecision`, `InsuranceStatusNotRequired`, `InsuranceStatusApplyDraft`, `InsuranceStatusEmailSentAwaitingPolicy`, `InsuranceStatusOverduePolicy`, `InsuranceStatusPolicyReceived`
  - Structs: `OpenCoverConfig`, `ShipmentInsuranceStatusSummary`, `ShipmentInsuranceDetail`, `SaveShipmentInsuranceInput`, `MarkInsuranceEmailSentInput`, `RecordInsurancePolicyInput`, `OverdueInsuranceAlert`

- [ ] **Step 1: Write the failing migration audit test**

Update `backend/database/migrations/migrations_audit_test.go` to expect migration version `30` and `180` tables, and add `TestMigration0030_OpenCoverInsuranceSchema`:

```go
func TestMigration0030_OpenCoverInsuranceSchema(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:?_foreign_keys=on")
	if err != nil {
		t.Fatalf("failed to open in-memory sqlite: %v", err)
	}
	defer db.Close()

	res, err := migrations.Run(context.Background(), db, "2.11.0", nil)
	if err != nil {
		t.Fatalf("migrations.Run failed: %v", err)
	}
	if res.CurrentVersion != 30 {
		t.Fatalf("expected version 30, got %d", res.CurrentVersion)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='shipment_insurance_intimations'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected shipment_insurance_intimations table to exist, count=%d err=%v", count, err)
	}
}
```

- [ ] **Step 2: Run migration audit test to verify it fails**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/database/migrations/... -run "TestReconciledAuthoritativeTableInventory|TestMigration0030_OpenCoverInsuranceSchema"`
Expected: FAIL (`expected 30 applied migrations, got 29` and missing table).

- [ ] **Step 3: Create `backend/database/migrations/sql/0030_open_cover_insurance.sql` and `backend/models/insurance.go`**

In `0030_open_cover_insurance.sql`, create `shipment_insurance_intimations` (with `shipment_id TEXT NOT NULL UNIQUE REFERENCES shipments(id) ON DELETE CASCADE`, all fields from Spec §4.1, and `idx_sii_overdue ON shipment_insurance_intimations(decision, email_sent_at, policy_number)`).
In `backend/models/insurance.go`, define all constants and JSON-tagged structs matching the Interfaces block above (camelCase JSON tags matching repo conventions).

- [ ] **Step 4: Run migration tests to verify they pass**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/database/migrations/...`
Expected: PASS (`CurrentVersion == 30`, `180` tables).

- [ ] **Step 5: Commit**

```bash
git add backend/database/migrations/sql/0030_open_cover_insurance.sql backend/database/migrations/migrations_audit_test.go backend/models/insurance.go
git commit -m "feat(db): add migration 0030 and models for open cover insurance intimations"
```

---

### Task 2: Backend Insurance Service (`backend/services/insurance`)

**Files:**
- Create: `backend/services/insurance/service.go`
- Create: `backend/services/insurance/service_test.go`

**Interfaces:**
- Consumes: `cbic_rates.Service.GetEffectiveRate(currency string, targetDate string) (models.CBICExchangeRate, error)`, `valuation.GetIncotermRule(incoterm string) valuation.IncotermRule`, `security.Service`, `audit.Service`, `models.*` from Task 1
- Produces:
  - `NewService(db *sql.DB, sec *security.Service, aud *audit.Service, cbic *cbic_rates.Service) *Service`
  - `(s *Service) SetDB(db *sql.DB)`
  - `(s *Service) GetConfig() (models.OpenCoverConfig, error)`
  - `(s *Service) SaveConfig(in models.OpenCoverConfig) (models.OpenCoverConfig, error)`
  - `(s *Service) GetForShipment(shipmentID string) (models.ShipmentInsuranceDetail, error)`
  - `(s *Service) ListStatusesForShipments(shipmentIDs []string) (map[string]models.ShipmentInsuranceStatusSummary, error)`
  - `(s *Service) SaveIntimation(in models.SaveShipmentInsuranceInput) (models.ShipmentInsuranceDetail, error)`
  - `(s *Service) MarkEmailSent(in models.MarkInsuranceEmailSentInput) (models.ShipmentInsuranceDetail, error)`
  - `(s *Service) RecordPolicyNumber(in models.RecordInsurancePolicyInput) (models.ShipmentInsuranceDetail, error)`
  - `(s *Service) ListOverdue(referenceDate string) ([]models.OverdueInsuranceAlert, error)`
  - `(s *Service) GetOverdueCount(referenceDate string) (int, error)`

- [ ] **Step 1: Write the failing unit tests in `backend/services/insurance/service_test.go`**

Cover all 4 backend Review Focus items plus config & batch status lookup:
- `TestIncotermScopeAndCBICRateResolution`:
  - `FOB` (USD) with verified today CBIC rate `84.50` → `isBuyerScope == true`, `liveCbicRate == 84.50`, `invoiceValueInr == round2(fc * 84.50)`, `invoiceValuePlus10Inr == round2(inr * 1.10)`.
  - `INR` invoice → `liveCbicRate == 1.0`, `cbicNotificationNo == "INR Base"`, `cbicRateMissing == false`.
  - `EUR` without today's verified CBIC rate → `cbicRateMissing == true`; `SaveIntimation` with `decision = "APPLY"` and `cbicExchangeRate = 0` returns an error.
  - `" cif "` (whitespace/lowercase) → `isBuyerScope == false`; manual override `decision = "APPLY"` persists on reload.
- `TestOverdueSevenDayBoundaryAndClearing`:
  - `emailSentAt` = 6 days ago (both `YYYY-MM-DD` and RFC3339 formats) → `isOverdue == false`, `GetOverdueCount` = 0.
  - `emailSentAt` = 7 days ago → `isOverdue == true`, `derivedStatus == OVERDUE_POLICY`, `GetOverdueCount` = 1, `ListOverdue` returns the shipment.
  - `RecordPolicyNumber` with `"POL-9988"` → `derivedStatus == POLICY_RECEIVED`, `isOverdue == false`, `GetOverdueCount` = 0.
- `TestRecordPolicyOnFrozenShipment`:
  - Shipment with `is_frozen = 1` → `RecordPolicyNumber` succeeds and persists `policyNumber` and `policyDate`.
- `TestConfigAndBatchStatuses`:
  - `SaveConfig` + `GetConfig` round-trip, default `policyReminderDays == 7`, and `ListStatusesForShipments` returns accurate summaries for multiple IDs in one call.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/insurance/...`
Expected: FAIL (`package ... not found` / undefined symbols).

- [ ] **Step 3: Implement `backend/services/insurance/service.go`**

Implement `Service` with:
- Helper `resolveTodayCBICRate(currency, today string)` checking `"INR"` first, then calling `s.cbic.GetEffectiveRate(currency, today)` (note: inject a `nowFunc func() time.Time` defaulting to `time.Now` for deterministic unit testing if needed, while `ListOverdue`/`GetOverdueCount` also accept `referenceDate`).
- Helper `deriveInsuranceStatus(decision, emailSentAt, policyNumber, refDate string, reminderDays int) (status string, daysSince int, isOverdue bool)` using `substr(emailSentAt, 1, 10)` parsed as `2006-01-02` so both `YYYY-MM-DD` and RFC3339 timestamps evaluate identically.
- Prefill defaults in `GetForShipment`: `DescriptionOfGoods` from `s.goods_category`, `Packaging` from `cfg.DefaultPackaging`, `LocationFrom` from supplier `country`, `LocationTo` from `cfg.DefaultLocationTo` (fallback active `company_profile.city`), `PortOfDischarge` from `cfg.DefaultPortOfDischarge`, `TransitMode` from `s.shipment_mode`, `BLAWBLRGRNo` from `s.bl_awb_number`, `BLAWBLRGRDate` from `s.bl_awb_date`.
- `audit.Service.RecordTableAudit` calls on `SaveConfig`, `SaveIntimation`, `MarkEmailSent`, and `RecordPolicyNumber`, plus invalidating `dashboard_metrics_cache` (`DELETE FROM dashboard_metrics_cache`) on mutations that change overdue counts.

- [ ] **Step 4: Run insurance service tests to verify they pass**

Run: `go test -v -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/insurance/...`
Expected: PASS (all tests green).

- [ ] **Step 5: Commit**

```bash
git add backend/services/insurance/service.go backend/services/insurance/service_test.go
git commit -m "feat(insurance): implement Open Cover insurance intimation service and tests"
```

---

### Task 3: Bootstrap Wiring, Wails Registration & Dashboard Overdue Alerts

**Files:**
- Modify: `backend/app/bootstrap/bootstrap.go:45-105,190-270,400-505`
- Modify: `main.go:80-120`
- Modify: `backend/models/dashboard_settings.go:11-35`
- Modify: `backend/services/dashboard/service.go:250-320,555-595`
- Modify: `backend/services/dashboard/dashboard_test.go`

**Interfaces:**
- Consumes: `insurance.NewService`, `insurance.Service.SetDB`
- Produces:
  - `Runtime.Insurance *insurance.Service` registered in `main.go`
  - `DashboardKPIs.OverdueInsurancePolicyCount int` (`json:"overdueInsurancePolicyCount"`)
  - `DashboardAlertItem` with `Kind: "INSURANCE_POLICY_OVERDUE"`, `Severity: "critical"`, `NavigationTarget: "/shipments?insuranceFilter=overdue"`

- [ ] **Step 1: Write the failing test in `backend/services/dashboard/dashboard_test.go`**

Add `TestDashboardOverdueInsuranceAlert` inserting an active shipment + `shipment_insurance_intimations` row with `decision = 'APPLY'`, `email_sent_at` 10 days ago, `policy_number = ''`, and asserting:
- `overview.KPIs.OverdueInsurancePolicyCount == 1`
- `overview.Alerts` contains an alert with `Kind == "INSURANCE_POLICY_OVERDUE"`, `Severity == "critical"`, `Count == 1`, `NavigationTarget == "/shipments?insuranceFilter=overdue"`.

- [ ] **Step 2: Run dashboard tests to verify failure**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/dashboard/... -run TestDashboardOverdueInsuranceAlert`
Expected: FAIL (`OverdueInsurancePolicyCount` undefined).

- [ ] **Step 3: Wire `Insurance` into `bootstrap.go`, `main.go`, `dashboard_settings.go`, and `dashboard/service.go`**

- In `bootstrap.go`: initialize `insuranceSvc := insurance.NewService(dbMgr.DB(), securitySvc, auditSvc, cbicRatesSvc)` (after `cbicRatesSvc`), assign `Insurance: insuranceSvc`, and rebind `r.Insurance.SetDB(newDB)` inside `RebindServices`.
- In `main.go`: add `application.NewService(rt.Insurance)` to the registered Wails services slice.
- In `dashboard_settings.go` & `dashboard/service.go`: compute `kpis.OverdueInsurancePolicyCount` using `open_cover_insurance_config` `policyReminderDays` (default 7) on active shipments (`s.deleted_at IS NULL`), and emit the `INSURANCE_POLICY_OVERDUE` alert in `buildAlerts`.

- [ ] **Step 4: Run Go tests across bootstrap and dashboard**

Run: `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/dashboard/... ./backend/app/bootstrap/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/app/bootstrap/bootstrap.go main.go backend/models/dashboard_settings.go backend/services/dashboard/service.go backend/services/dashboard/dashboard_test.go
git commit -m "feat(insurance): wire insurance service into Wails runtime and dashboard overdue alerts"
```

---

### Task 4: Wails Bindings, Frontend Service & 15-Column Excel Export

**Files:**
- Generate/Update: `frontend/bindings/...` (via `wails3 generate bindings` if available, or matching generated TS service/models)
- Create: `frontend/src/services/insurance-service.ts`
- Create: `frontend/src/lib/insurance-declaration-export.ts`
- Create: `frontend/src/lib/insurance-declaration-export.test.ts`
- Modify: `frontend/src/lib/app-events.ts:1-6`
- Modify: `frontend/src/services/dashboard-settings-service.ts` (if `DashboardKPIs` TS type is mirrored manually outside generated bindings — check first)

**Interfaces:**
- Produces:
  - `insuranceService` in `frontend/src/services/insurance-service.ts` (all methods wrapped via `wrapServiceBindings`)
  - `buildOpenCoverDeclarationWorkbook(rows: OpenCoverDeclarationRow[]) => Promise<ExcelJS.Workbook>`
  - `exportOpenCoverDeclarationExcel(rows: OpenCoverDeclarationRow[], fileName?: string) => Promise<void>`
  - `buildInsuranceIntimationEmailDraft(detail: ShipmentInsuranceDetail, config: OpenCoverConfig) => { to: string; cc: string; subject: string; body: string; mailtoUrl: string }`
  - `AppActionEvent` variant `{ type: 'insurance-updated' }`

- [ ] **Step 1: Write failing unit tests in `frontend/src/lib/insurance-declaration-export.test.ts`**

Test Review Focus #5 and email draft generation:
- Assert worksheet name is exactly `'Open Cover _ Declaration Format'`.
- Assert `views[0]` freezes row 1 (`state: 'frozen', ySplit: 1`).
- Assert row 1 headers A1–O1 match character-for-character:
  `['Sl No', 'Invoice No.', 'Invoice Date', 'Description of goods', 'Packaging', 'Invoice Value', 'invoice Value+10%', 'Final Sum Insured', 'Transit Mode', 'Location From', 'Location To', 'Port of Loading', 'Port of Discharge', 'Awb\\Bl\\LR\\GR No', 'Awb\\Bl\\LR\\GR Date']`.
- Assert `Invoice No.` `'0045/26-27'` is preserved as string with `numFmt === '@'` and row 2 cell `G2` has formula `ROUND(F2*1.1,2)` with cached result equal to `round2(F2 * 1.1)`.
- Assert `buildInsuranceIntimationEmailDraft` includes Open Cover Policy No., Invoice No., Final Sum Insured, and builds a valid `mailto:` URL.

- [ ] **Step 2: Run Vitest to verify test fails**

Run: `npm --prefix frontend test -- src/lib/insurance-declaration-export.test.ts`
Expected: FAIL (`Cannot find module './insurance-declaration-export'`).

- [ ] **Step 3: Generate Wails bindings, implement `insurance-service.ts`, `insurance-declaration-export.ts`, and update `app-events.ts`**

- Run `wails3 generate bindings -clean=false` (check `build/Taskfile.yml` `generate:bindings` command) to emit `frontend/bindings/github.com/janayuv/import-manager-next/backend/services/insurance/service.js` and updated `models.js`.
- Create `frontend/src/services/insurance-service.ts` wrapping raw bindings with `wrapServiceBindings` (satisfying `bindings-boundary.test.ts`).
- Implement `insurance-declaration-export.ts` using `ExcelJS` (`import('exceljs')`, matching `transit-shipment-export.ts` pattern) and `download.ts` (`downloadBuffer` / blob download for `.xlsx`).
- Add `{ type: 'insurance-updated' }` to `frontend/src/lib/app-events.ts`.

- [ ] **Step 4: Run frontend export and bindings boundary tests**

Run: `npm --prefix frontend test -- src/lib/insurance-declaration-export.test.ts src/services/bindings-boundary.test.ts`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add frontend/bindings frontend/src/services/insurance-service.ts frontend/src/lib/insurance-declaration-export.ts frontend/src/lib/insurance-declaration-export.test.ts frontend/src/lib/app-events.ts
git commit -m "feat(frontend): add Wails insurance bindings, service, and 15-col declaration Excel export"
```

---

### Task 5: Open Cover Settings Card (`SettingsPage.tsx`)

**Files:**
- Modify: `frontend/src/pages/SettingsPage.tsx`
- Test: `frontend/src/pages/SettingsOpenCover.test.tsx` (or extend settings tests)

**Interfaces:**
- Consumes: `insuranceService.getConfig()`, `insuranceService.saveConfig(config)`

- [ ] **Step 1: Write failing test in `frontend/src/pages/SettingsOpenCover.test.tsx`**

Render `SettingsPage` with mocked `insuranceService.getConfig` returning defaults, fill in `Open Cover Policy No.`, `Agent Name`, `Agent Email`, `Default Location To`, `Default Port of Discharge`, click **Save Insurance Settings**, and assert `insuranceService.saveConfig` is called with the expected `OpenCoverConfig` payload.

- [ ] **Step 2: Run Vitest to verify test fails**

Run: `npm --prefix frontend test -- src/pages/SettingsOpenCover.test.tsx`
Expected: FAIL (`Unable to find element` for Open Cover Insurance settings).

- [ ] **Step 3: Add Open Cover Insurance Policy & Agent card to `frontend/src/pages/SettingsPage.tsx`**

Add state loading `insuranceService.getConfig()` on mount and a dedicated `Card` for editing `openCoverPolicyNumber`, `agentName`, `agentEmail`, `agentCc`, `defaultPackaging`, `defaultLocationTo`, `defaultPortOfDischarge`, and `policyReminderDays` (default `7`), gated by `canWrite`.

- [ ] **Step 4: Run Settings test and type-check**

Run: `npm --prefix frontend test -- src/pages/SettingsOpenCover.test.tsx && npm --prefix frontend run type-check`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add frontend/src/pages/SettingsPage.tsx frontend/src/pages/SettingsOpenCover.test.tsx
git commit -m "feat(settings): add Open Cover insurance agent and policy configuration card"
```

---

### Task 6: Shipment Insurance Intimation Dialog & Shipments Table Integration

**Files:**
- Create: `frontend/src/components/shipment/ShipmentInsuranceDialog.tsx`
- Modify: `frontend/src/pages/ShipmentsPage.tsx`
- Test: `frontend/src/pages/ShipmentsInsurance.test.tsx`

**Interfaces:**
- Consumes: `insuranceService`, `buildInsuranceIntimationEmailDraft`, `exportOpenCoverDeclarationExcel`, `openExternalURL` (from `@/services/app-service`), `emitAppAction`
- Produces:
  - `<ShipmentInsuranceDialog open shipmentId canWrite onClose onSaved />`
  - Per-row Insurance Intimation icon button in `ShipmentsPage.tsx` Actions column (available on active & frozen shipments)
  - Overdue Policy warning banner + filter (`?insuranceFilter=overdue`) in `ShipmentsPage.tsx`

- [ ] **Step 1: Write failing component/integration tests in `frontend/src/pages/ShipmentsInsurance.test.tsx`**

Test:
- Rendering `ShipmentsPage` calls `insuranceService.listStatusesForShipments` and `insuranceService.getOverdueCount`, showing an overdue banner when `overdueCount > 0` and an Insurance Intimation icon button (`aria-label="Insurance intimation for SHP-1"`) on both non-frozen and frozen rows.
- Clicking the icon opens `ShipmentInsuranceDialog`, displays Incoterm scope (`Buyer Scope — Open Cover Applicable` for `FOB`, `Seller Scope — Insurance Included by Seller` for `CIF`), auto-populates today's CBIC exchange rate & `Invoice Value + 10%`, lets the user choose `Apply Insurance` or `Not Required`, export `.xlsx`, copy/open `mailto:` draft, mark email sent, and save a `Policy No.` (emitting `insurance-updated`).

- [ ] **Step 2: Run Vitest to verify tests fail**

Run: `npm --prefix frontend test -- src/pages/ShipmentsInsurance.test.tsx`
Expected: FAIL.

- [ ] **Step 3: Implement `ShipmentInsuranceDialog.tsx` and integrate into `ShipmentsPage.tsx`**

- Build `ShipmentInsuranceDialog.tsx` with:
  - Scope & status badges (`PENDING_DECISION`, `APPLY_DRAFT`, `EMAIL_SENT_AWAITING_POLICY`, `OVERDUE_POLICY`, `POLICY_RECEIVED`, `NOT_REQUIRED`)
  - Manual decision toggle (`APPLY` vs `NOT_REQUIRED`) + optional reason
  - Today's CBIC rate banner (with warning + editable rate input if `cbicRateMissing`, plus "Refresh Today's CBIC Rate" button)
  - Editable 15-column declaration fields (`descriptionOfGoods`, `packaging`, `invoiceValueInr`, `invoiceValuePlus10Inr`, `finalSumInsuredInr`, `transitMode`, `locationFrom`, `locationTo`, `portOfLoading`, `portOfDischarge`, `blAwbLrGrNo`, `blAwbLrGrDate`)
  - Buttons: **Save Decision & Details**, **Export Declaration (.xlsx)**, **Copy Email Draft**, **Open Mail App**, **Mark Email Sent** (date input defaulting to today)
  - Policy Receipt section: `policyNumber`, `policyDate`, `remarks`, **Save Policy No.**
- Integrate into `ShipmentsPage.tsx`:
  - Batch fetch `listStatusesForShipments` for current page rows + `getOverdueCount`
  - Add status-colored Insurance Intimation icon button in `actions` column (available even when `sh.isFrozen === true`)
  - Add top overdue banner + `?insuranceFilter=overdue` ("Show Overdue Only") toggle; when active, load `insuranceService.listOverdue()` and resolve those shipments via `shipmentService.getById` (in parallel) so overdue shipments on later pages are always visible regardless of table pagination

- [ ] **Step 4: Run Shipments tests & type-check**

Run: `npm --prefix frontend test -- src/pages/ShipmentsInsurance.test.tsx src/pages/ShipmentsInvoices.test.tsx && npm --prefix frontend run type-check`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add frontend/src/components/shipment/ShipmentInsuranceDialog.tsx frontend/src/pages/ShipmentsPage.tsx frontend/src/pages/ShipmentsInsurance.test.tsx
git commit -m "feat(shipments): add Open Cover insurance intimation icon, dialog, and overdue banner"
```

---

### Task 7: Sidebar Overdue Badge & Dashboard Action Suggestion

**Files:**
- Modify: `frontend/src/components/layout/AppShell.tsx:68-105,220-230,325-405`
- Modify: `frontend/src/components/dashboard/dashboard-utils.ts:210-245`
- Modify: `frontend/src/components/dashboard/Dashboard.test.tsx` (verify/add overdue insurance suggestion test)

**Interfaces:**
- Consumes: `insuranceService.getOverdueCount()`, `subscribeAppActions` (`'insurance-updated'`), `DashboardOverview.kpis.overdueInsurancePolicyCount`

- [ ] **Step 1: Write failing test in `frontend/src/components/dashboard/Dashboard.test.tsx`**

Add unit test verifying `buildDashboardSuggestions` produces an `urgent` suggestion (`id: 'overdue-insurance-policy'`) navigating to `/shipments?insuranceFilter=overdue` when `kpis.overdueInsurancePolicyCount > 0`.

- [ ] **Step 2: Run Dashboard test to verify failure**

Run: `npm --prefix frontend test -- src/components/dashboard/Dashboard.test.tsx`
Expected: FAIL.

- [ ] **Step 3: Update `AppShell.tsx` and `dashboard-utils.ts`**

- In `AppShell.tsx`: add `'insuranceOverdue'` to `badgeKey` union, attach `badgeKey: 'insuranceOverdue'` to the `/shipments` nav item, fetch `insuranceService.getOverdueCount()` alongside `gmailPendingCount`, and refresh on `'insurance-updated'` app events. Render destructive/amber badge when `insuranceOverdueCount > 0`.
- In `dashboard-utils.ts`: add urgent suggestion when `k.overdueInsurancePolicyCount > 0` with `action: { kind: 'navigate', path: '/shipments?insuranceFilter=overdue' }`.

- [ ] **Step 4: Run full frontend & Go test suites**

Run:
- `go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/...`
- `npm --prefix frontend test`
- `npm --prefix frontend run build`
Expected: All Go tests, Vitest tests, TypeScript checks, and production Vite build pass cleanly.

- [ ] **Step 5: Commit**

```bash
git add frontend/src/components/layout/AppShell.tsx frontend/src/components/dashboard/dashboard-utils.ts frontend/src/components/dashboard/Dashboard.test.tsx
git commit -m "feat(notifications): add 7-day overdue insurance policy badges in sidebar and dashboard"
```
