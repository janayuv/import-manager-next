# Tally Prime Integration Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the Tally Prime Invoice Entry, BOE Entry, Preview & Pre-Flight Safety Gate, XML Export Fallback, and Name Mapping modules across the Go/Wails backend and React/TypeScript frontend without risking Tally Prime data corruption.

**Architecture:** A new `backend/services/tally` Go package reads current BOE calculations via `boe_entry.Service.LoadShipmentContext`, computes whole-INR Accounting (`As Voucher`) entries with `pkg/finance/money`, validates against a service-mutex-guarded Safety Gate and filtered TDL XML queries over HTTP (`localhost` or private LAN), and persists isolated per-company settings, mappings, and `PUSHING`/`PUSHED`/`UNKNOWN`/`INCIDENT` audit logs in SQLCipher (`0032`). The React frontend adds `/tally-push` (Queue + Preview Dialog) and `/tally-mapping` (Connection, Company GUID Lock, Master Sync, Mappings, Audit Log), gated by `tally.push` and a Phase 1a/1b `live_push_enabled` flag.

**Tech Stack:** Go 1.26, Wails v3, SQLCipher (`go-sqlcipher/v4`), `encoding/xml`, `pkg/finance/money`, React 19, TypeScript 5.8, Tailwind CSS v4, Radix UI, Vitest, Testing Library.

**Spec:** [2026-12-16-tally-prime-integration-design.md](../../superpowers/specs/2026-12-16-tally-prime-integration-design.md) (and [2026-12-16-tally-prime-integration-review.md](../../superpowers/specs/2026-12-16-tally-prime-integration-review.md))

## Global Constraints

- **Data Safety First:** Never touch `.900` files or drive Tally UI; use Tally XML-over-HTTP (`ACTION="Create"` only — never `Alter`, `Delete`, or auto-create masters).
- **Whole INR & Single Rounding:** Zero decimal places on all voucher amounts; round half away from zero via `pkg/finance/money` (Invoice Entry uses a single `money.ApplyRate` round directly to whole rupees).
- **Gross BOE Basis (D-1):** Always use gross `CustomsDutyTotal` and `BCDTotal`; never show or split RoDTEP scrip details in Tally Preview or XML.
- **Zero-Line Rule:** Block if `igstINR < 0 || customsDutyPaidINR < 0 || grandTotalINR <= 0`; omit any `0`-INR `Dr` line from Tally XML while showing `"0 (omitted in XML)"` in Preview.
- **Narration Format:** Per-100 currencies (`KRW`, `JPY`) format `Exch Rate:<rate*100>/100` rounded to `1e-6` before `strconv.FormatFloat(..., 'f', -1, 64)`; rupee totals use plain digits `Rs.123456`.
- **Desktop Only:** Excluded from `mobile_sync` and mobile builds; all exported `tally.Service` methods must be explicitly classified in `readonly_guard_dev.go` and `readonly_guard_test.go`.
- **Test Verification:** Backend runs with `$env:CGO_ENABLED="1"; go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" -race ./...`; frontend runs `npm run type-check` and `npm test`.

## Review Focus

1. **Concurrent `PushBothVouchers` + `SwitchCompany`:** Running `PushBothVouchers` while `SwitchCompany` calls `SetDB` must serialize on the service mutex, surface `"Waiting for Tally push to finish"`, keep `db` pinned per push, and recover `PUSHING` → `UNKNOWN` on newly opened company DBs *(Task 4)*.
2. **Adopting `XML_EXPORTED` on Subsequent Live Push:** If a user exports XML (`XML_EXPORTED`), imports it manually in Tally, and later triggers a live push, pre-flight must find the matching `REMOTEID` in Tally and adopt the row as `PUSHED` instead of failing or duplicating *(Task 4)*.
3. **Legacy Date Formats & Missing Delivery Date:** Older shipments with `DD/MM/YYYY` `invoice_date` or `be_date` must normalize via `validation.NormalizeDate`, unparseable dates must block Preview/Export, and empty `factory_delivery_date` must fall back to `NULLIF(TRIM(date_of_delivery), '')` *(Task 2)*.
4. **LAN Hostname DNS & Metadata SSRF Guard:** Hostnames like `ACCOUNTS-PC` must resolve via `net.LookupIP` and block public IPs or link-local metadata (`169.254.169.254`), permitting only `IsLoopback() || IsPrivate()` *(Task 3)*.
5. **Phase 1b `live_push_enabled` & Non-Admin Lock:** `PushVoucher` / `PushBothVouchers` must reject live HTTP writes when `live_push_enabled == 0`, and non-Administrator users must be blocked from enabling `live_push_enabled` *(Task 4)*.

---

### Task 1: Migration `0032` Schema & `tally.push` RBAC Permission

**Files:**
- Create: `backend/database/migrations/sql/0032_tally_prime_integration.sql`
- Create: `backend/database/migrations/tally_migration_test.go`
- Modify: `backend/database/migrations/migrations_audit_test.go:25-58`
- Modify: `backend/app/bootstrap/bootstrap_test.go:22-24`
- Modify: `backend/services/security/rbac.go:22-96`
- Create: `backend/services/security/rbac_tally_test.go`

**Interfaces:**
- Consumes: `migrations.Run`, `security.Role`, `security.RolePermissions`
- Produces: Tables `tally_settings`, `tally_ledger_cache`, `tally_voucher_type_cache`, `tally_supplier_mappings`, `tally_category_mappings`, `tally_voucher_logs` (with `idx_tally_active_push` & `idx_tally_logs_shipment`); `security.PermTallyPush = "tally.push"`.

- [ ] **Step 1: Write failing migration & RBAC tests**

Create `backend/database/migrations/tally_migration_test.go` testing `migrations.Run` applies version 32, seeds `tally_settings (id=1)` with default values (`Purchase`, `Import Purchases`, `live_push_enabled=0`, `invoice_supplier_ref_type='New Ref'`, `boe_advance_ref_type='New Ref'`), enforces `COLLATE NOCASE` uniqueness on `tally_ledger_cache(name)` and `tally_category_mappings(goods_category)`, enforces partial unique index `idx_tally_active_push` across `('PUSHING','PUSHED','UNKNOWN','INCIDENT')`, and permits multiple `'FAILED'`/`'XML_EXPORTED'`/`'RESET'` rows for the same `(shipment_id, entry_kind)`.

Create `backend/services/security/rbac_tally_test.go` asserting `PermTallyPush == "tally.push"` is in `AllPermissions`, granted to `RoleAdministrator` and `RoleManager`, and denied for `RoleOperator` and `RoleViewer`.

- [ ] **Step 2: Run tests to verify failure**

Run: `$env:CGO_ENABLED="1"; go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/database/migrations/... ./backend/services/security/...`
Expected: FAIL (`expected version 32` / `undefined: PermTallyPush`).

- [ ] **Step 3: Create `0032_tally_prime_integration.sql` and update `rbac.go` + migration count assertions**

- Write `backend/database/migrations/sql/0032_tally_prime_integration.sql` matching Spec §4 exactly (`tally_settings`, `tally_ledger_cache`, `tally_voucher_type_cache`, `tally_supplier_mappings`, `tally_category_mappings`, `tally_voucher_logs`, `idx_tally_active_push`, `idx_tally_logs_shipment`, and `INSERT OR IGNORE INTO tally_settings (id) VALUES (1);`).
- Update `backend/database/migrations/migrations_audit_test.go` (`CurrentVersion != 32`, `len(tables) != 186`).
- Update `backend/app/bootstrap/bootstrap_test.go` (`CurrentVersion != 32 || AppliedCount != 32`).
- Add `PermTallyPush = "tally.push"` to `backend/services/security/rbac.go` (`const`, `AllPermissions`, `managerPermissions`).

- [ ] **Step 4: Run tests to verify pass**

Run: `$env:CGO_ENABLED="1"; go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" -race ./backend/database/migrations/... ./backend/services/security/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add backend/database/migrations/sql/0032_tally_prime_integration.sql backend/database/migrations/tally_migration_test.go backend/database/migrations/migrations_audit_test.go backend/app/bootstrap/bootstrap_test.go backend/services/security/rbac.go backend/services/security/rbac_tally_test.go
git commit -m "feat(tally): add schema migration 0032 and tally.push RBAC permission"
```

---

### Task 2: Tally Domain Models, Money Rounding & Pure Voucher Preview Mapper

**Files:**
- Create: `backend/models/tally.go`
- Create: `backend/services/tally/mapper.go`
- Test: `backend/services/tally/mapper_test.go`

**Interfaces:**
- Consumes: `models.BOECalculationContext`, `models.BOEDetail`, `models.Supplier`, `money.GetCurrency`, `money.ApplyRate`, `money.RoundNearestRupee`, `money.RoundFloatToRupeePaise`, `validation.NormalizeDate`
- Produces:
  - Models: `TallySettings`, `TallyLedger`, `TallyVoucherType`, `TallySupplierMapping`, `TallyCategoryMapping`, `TallyVoucherLine`, `TallyVoucherPreview`, `TallyPreviewRequest`, `TallyPushRequest`, `TallySafetyCheck`, `TallySafetyReport`, `TallyPushQueueRow`, `TallyVoucherLog`, `TallyDriftDiff`, `TallyVerifyResult`, `TallyPushResult`, `TallyPushBothResult`, `TallyXMLResult`
  - Functions in `package tally`: `BuildVoucherPreview(input MapperInput) (models.TallyVoucherPreview, error)`, `ComputeSourceHash(src VoucherSourceInputs) string`, `EvaluateEligibility(ctx models.BOECalculationContext, boe *models.BOEDetail) (bool, string)`

- [ ] **Step 1: Write failing unit & property tests in `backend/services/tally/mapper_test.go`**

Include tests for:
1. `TestBuildInvoiceVoucher_KRWSingleRound`: `InvoiceValue = 20791296` KRW, `ExchangeRate = 0.0725`, `InvDate = 2026-10-08`, `BEDate = 2026-11-03`, `CustomsDutyTotal = 325293`, `DeliveryDate = 2026-12-16` → asserts `Amount == 1507369` (`Cr` Supplier, `Dr` Purchase), `PrimaryRefNo == "CNF-2610-03/08.10.26"`, narration contains `KRW :20791296 Exch Rate:7.25/100` and `Rs.325293`.
2. `TestBuildInvoiceVoucher_NoDoubleRounding`: `InvoiceValue = 1.00` USD (`ScaleFactor = 100`), `ExchangeRate = 100.495` → asserts `Amount == 100` (single round, not `101`).
3. `TestBuildBOEVoucher_StandardAndCEPAZeroBCD`: Standard case (`IGST=108729`, `BCD+SWS+Interest=216564`, `GrandTotal=325293`) and CEPA 0% BCD/SWS (`IGST=50000`, `BCD=0`, `SWS=0`, `Interest=0`, `GrandTotal=50000`) → asserts `customsDutyPaidINR == 0` is allowed with `OmittedInXML = true`, `Dr == Cr == 50000`, and `BOERefNo == "4808561/02.11.26"`.
4. `TestBuildBOEVoucher_RandomizedDrEqualsCrAndDriftBlock`: Randomized table/fuzz over `BCDTotal`, `SWSTotal`, `IGSTTotal`, `Interest`, negative `RoundOffAdjustment`, and mismatched `CustomsDutyTotal` (simulating `OtherCustomsDutiesTotal`) → balanced cases always pass `Sum(Dr) == Sum(Cr)`, mismatched components block with delta message.
5. `TestMapper_LegacyDatesAndDeliveryFallback` *(Review Focus #3)*: `invoice_date = "08/10/2026"` normalizes cleanly to `08.10.26`; unparseable `be_date = "invalid"` returns an explicit error; empty `factory_delivery_date` falls back to `date_of_delivery`; empty both sets `MissingDeliveryDate = true` and leaves `VoucherDate = ""`.
6. `TestComputeSourceHash_IgnoresPreviewEdits`: Changing `VoucherDate`, `PrimaryRefNo`, `BOERefNo`, or `Narration` overrides does not change `SourceHash`; changing `IGSTTotal` or `ExchangeRate` changes `SourceHash`.

- [ ] **Step 2: Run tests to verify failure**

Run: `$env:CGO_ENABLED="1"; go test ./backend/services/tally/...`
Expected: FAIL (`no Go files`).

- [ ] **Step 3: Implement `backend/models/tally.go` and `backend/services/tally/mapper.go`**

- Define all Wails-serializable structs in `backend/models/tally.go` with camelCase JSON tags.
- Implement `BuildVoucherPreview`, `ComputeSourceHash`, `EvaluateEligibility`, `formatDDMMYY`, `formatExchRate` (with `per100 = map[string]bool{"KRW": true, "JPY": true}` and `math.Round(v*1e6)/1e6`), `formatInvoiceValue` (`money.GetCurrency`), single-round `computeInvoiceAmountINR` (`money.ApplyRate`), and `computeBOEAmounts` (`grandTotalINR - igstINR` with component assertion) in `backend/services/tally/mapper.go`.

- [ ] **Step 4: Run tests to verify pass**

Run: `$env:CGO_ENABLED="1"; go test -race ./backend/services/tally/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add backend/models/tally.go backend/services/tally/mapper.go backend/services/tally/mapper_test.go
git commit -m "feat(tally): add models and whole-INR voucher preview mapper"
```

---

### Task 3: Tally Network Guard, Golden XML Baseline & XML-over-HTTP Client

**Files:**
- Create: `backend/services/tally/xml.go`
- Create: `backend/services/tally/client.go`
- Create: `backend/services/tally/testdata/golden_purchase.xml`
- Create: `backend/services/tally/testdata/golden_import_purchases.xml`
- Test: `backend/services/tally/client_test.go`

**Interfaces:**
- Consumes: `models.TallyVoucherPreview`, `models.TallySettings`, `models.TallyLedger`, `models.TallyVoucherType`
- Produces:
  - `ValidateTallyServerURL(rawURL string) error` (exported/package helper)
  - `BuildCreateVoucherXML(companyName string, preview models.TallyVoucherPreview, includeGSTR2B bool) ([]byte, error)`
  - `ParseImportResponse(body []byte) (TallyImportOutcome, error)`
  - `TallyClient` methods: `GetLoadedCompanies(ctx)`, `FetchLedgers(ctx, companyName)`, `FetchVoucherTypes(ctx, companyName)`, `FetchPendingBills(ctx, companyName, ledgerName)`, `FindExistingVoucher(ctx, companyName, fyStart, fyEnd, voucherType, remoteID, refNo, amountINR)`, `SendCreateVoucher(ctx, xmlBytes)`

- [ ] **Step 1: Obtain or seed golden baseline fixtures (`T1`) and write failing tests in `client_test.go`**

- Place golden baseline templates in `backend/services/tally/testdata/golden_purchase.xml` and `golden_import_purchases.xml` *(NOTE: replace/confirm with live TallyPrime exports before turning on Phase 1b `live_push_enabled`)*.
- Write `client_test.go` tests:
  1. `TestValidateTallyServerURL_LoopbackLANAndMetadataSSRF` *(Review Focus #4)*: Allows `http://localhost:9000`, `http://127.0.0.1:9000`, `http://192.168.1.50:9000`; rejects `http://169.254.169.254:9000`, `http://8.8.8.8:9000`, `ftp://localhost:9000`, and hostnames resolving (via injectable resolver) to public or `169.254.x.x` IPs.
  2. `TestBuildCreateVoucherXML_GoldenDiffAndEscaping`: Compares generated XML tag structure against `golden_purchase.xml` and `golden_import_purchases.xml`; verifies `&`, `<`, `"`, newlines in supplier name (`A & B Co., Ltd.`) and narration are escaped cleanly; verifies `0`-INR Dr lines are omitted; verifies `<BILLALLOCATIONS.LIST>` is emitted **only** when `IsBillwiseOn == true`; verifies `PARTYLEDGERNAME` is set on `Purchase`.
  3. `TestParseImportResponse_CreatedVsAlteredIncident`: `CREATED=1, ALTERED=0, ERRORS=0` → `Success`; `CREATED=0, ALTERED=1, ERRORS=0` → `AlteredIncident=true`; `ERRORS=1` with `<LINEERROR>` → returns `LINEERROR` message.
  4. `TestClient_MockHTTP_CollectionsAndTimeout`: Uses `httptest.Server` to test `GetLoadedCompanies`, `FetchLedgers` (`IsBillWiseOn`), `FetchVoucherTypes` (`NumberingMethod`), `FetchPendingBills`, `FindExistingVoucher` (asserts TDL request contains `<FILTER>` and does NOT export full Day Book), and timeout error classification (`errors.Is(err, context.DeadlineExceeded)` / `net.Error` timeout).

- [ ] **Step 2: Run tests to verify failure**

Run: `$env:CGO_ENABLED="1"; go test ./backend/services/tally/...`
Expected: FAIL (`undefined: ValidateTallyServerURL` etc.).

- [ ] **Step 3: Implement `xml.go` and `client.go`**

- Use Go `encoding/xml` structs for all request/response envelopes (`ENVELOPE`, `HEADER`, `BODY`, `IMPORTDATA`, `TALLYMESSAGE`, `VOUCHER`, `ALLLEDGERENTRIES.LIST`, `BILLALLOCATIONS.LIST`, `EXPORTDATA`).
- Implement `ValidateTallyServerURL` with `net.LookupIP` check allowing `ip.IsLoopback() || ip.IsPrivate()`.
- Implement configurable HTTP client timeouts (`read_timeout_sec`, `write_timeout_sec`).

- [ ] **Step 4: Run tests to verify pass**

Run: `$env:CGO_ENABLED="1"; go test -race ./backend/services/tally/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add backend/services/tally/xml.go backend/services/tally/client.go backend/services/tally/client_test.go backend/services/tally/testdata/
git commit -m "feat(tally): add safe XML builder, URL scope guard, and HTTP client"
```

---

### Task 4: Pre-Flight Safety Gate & Concurrency-Safe `tally.Service`

**Files:**
- Create: `backend/services/tally/safety.go`
- Create: `backend/services/tally/service.go`
- Test: `backend/services/tally/service_test.go`

**Interfaces:**
- Consumes: `boe_entry.Service.LoadShipmentContext`, `audit.Service.RecordTableAuditTx`, `security.Service.RequirePermission`, `mapper.go`, `client.go`, `xml.go`
- Produces: `tally.NewService(db, boeEntry, sec, aud, companyIDProvider)` and Wails-bound methods:
  - Read-only local (`PermDataRead`): `ListEligibleShipments(search string) ([]models.TallyPushQueueRow, error)`, `GetSettings() (models.TallySettings, error)`, `GetMappings() (models.TallyMappingsBundle, error)`, `GetCachedMasters() (models.TallyCachedMasters, error)`, `PreviewShipmentVouchers(shipmentID string) (models.TallyShipmentPreviews, error)`, `ListPushLogs(shipmentID string) ([]models.TallyVoucherLog, error)`, `IsPushInProgress() bool`
  - Network/Mutating (`PermTallyPush` unless noted): `TestConnection(serverURL string, readTimeoutSec int) (models.TallyConnectionResult, error)`, `SyncFromTally() (models.TallySyncResult, error)`, `RunSafetyCheck(req models.TallyPushRequest) (models.TallySafetyReport, error)`, `SaveSettings(in models.TallySettingsInput) (models.TallySettings, error)` *(live_push_enabled toggle requires Administrator role check)*, `SaveMappings(in models.TallyMappingsInput) (models.TallyMappingsBundle, error)`, `ExportVoucherXML(req models.TallyPushRequest) (models.TallyXMLResult, error)`, `PushVoucher(req models.TallyPushRequest) (models.TallyPushResult, error)`, `PushBothVouchers(invoiceReq, boeReq models.TallyPushRequest) (models.TallyPushBothResult, error)`, `VerifyPushStatus(logID string) (models.TallyVerifyResult, error)`, `ResetPushLock(logID, reason string) error`
  - Lifecycle: `SetDB(db *sql.DB, companyID string)`, `RecoverInterruptedPushes() error`

- [ ] **Step 1: Write failing integration tests in `backend/services/tally/service_test.go`**

Using SQLCipher in-memory/temp DB migrated to `0032` + seeded shipment/invoice/BOE/calculation + `httptest.Server` mock Tally:
1. `TestPushVoucher_LivePushDisabledBlock` *(Review Focus #5)*: Blocks when `live_push_enabled == 0`; non-Admin calling `SaveSettings` with `LivePushEnabled = true` is rejected.
2. `TestPushVoucher_CompanyGUIDLockAndBooksPeriod`: Blocks on GUID mismatch against loaded companies, `voucherDate < BooksFrom`, and `voucherDate <= tally_lock_date`; warns when voucher FY differs from BE FY.
3. `TestPushVoucher_AgstRefMissingOrInsufficientBill`: Blocks when `boe_advance_ref_type == 'Agst Ref'` and Tally pending bill is missing or `< grandTotalINR`.
4. `TestPushVoucher_TimeoutBecomesUnknownAndVerifies`: Mock Tally delays past `write_timeout_sec` → log transitions `PUSHING` → `UNKNOWN` (second push blocked); `VerifyPushStatus` queries Tally by `REMOTEID` and resolves to `PUSHED` with `tally_master_id` (or `FAILED` if absent).
5. `TestPushVoucher_AlteredBecomesIncident`: Mock Tally returns `ALTERED=1` → log transitions to `INCIDENT` with `altered_count=1`, blocks subsequent pushes, allows `VerifyPushStatus` or `ResetPushLock`.
6. `TestExportXML_OfflineChecksAndAdoptOnLivePush` *(Review Focus #2)*: `ExportVoucherXML` skips live `BooksFrom`/company check, emits `BooksPeriodVerified=false`, writes `XML_EXPORTED`; subsequent `PushVoucher` finds `REMOTEID` in mock Tally and adopts row as `PUSHED` without re-sending `Create`.
7. `TestSetDB_WaitsForPushAndRecoversStuckPushing` *(Review Focus #1)*: Goroutine calling `SetDB(newDB, "COMP-2")` blocks while mock Tally push holds `mu`, recovers stuck `PUSHING` rows in `newDB` to `UNKNOWN`, and never writes `COMP-1`'s log into `newDB`.
8. `TestPushBothVouchers_IndependentSequential`: First (`INVOICE`) succeeds, second (`BOE`) fails → `INVOICE` remains `PUSHED` and `BOE` logs `FAILED` (no rollback).
9. `TestDriftDetection_AfterBOEEdit`: Editing `boe_calculations` updates `source_hash` mismatch → `ListEligibleShipments` sets `ChangedAfterPush = true` with `TallyDriftDiff`.

- [ ] **Step 2: Run tests to verify failure**

Run: `$env:CGO_ENABLED="1"; go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" ./backend/services/tally/...`
Expected: FAIL (`undefined: NewService`).

- [ ] **Step 3: Implement `safety.go` and `service.go`**

- Implement `safety.go` with the 5 pre-flight checks (`CheckLocalLockAndEligibility`, `CheckMathInputsAndBooksPeriod`, `CheckLoadedCompanyGUID`, `CheckLiveMastersAndBillwise`, `CheckLiveDuplicateAndAdopt`) plus offline subset for `ExportVoucherXML`.
- Implement `service.go` with single service-level `sync.Mutex`, `db := s.db` capture inside `PushVoucher`, `PUSHING` pre-HTTP DB insert, `UNKNOWN` timeout handling, `INCIDENT` `ALTERED > 0` handling, `RecoverInterruptedPushes` inside `SetDB`, and `s.audit.RecordTableAuditTx` on all settings/mapping/push/export/reset mutations.
- Implement `newTallyClient(settings)` helper (with optional test factory injection for `httptest.Server` / custom resolver).

- [ ] **Step 4: Run tests to verify pass**

Run: `$env:CGO_ENABLED="1"; go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" -race ./backend/services/tally/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add backend/services/tally/safety.go backend/services/tally/service.go backend/services/tally/service_test.go
git commit -m "feat(tally): implement 5-check safety gate and concurrency-safe service"
```

---

### Task 5: Wails Wiring, `SetDB` Company Switching, `readonly_guard` & TS Bindings

**Files:**
- Modify: `backend/app/bootstrap/bootstrap.go:57-520`
- Modify: `main.go:80-122`
- Modify: `readonly_guard_dev.go:36-210`
- Modify: `readonly_guard_test.go:40-211`
- Create: `frontend/src/services/tally-service.ts`
- Generated: `frontend/bindings/github.com/janayuv/import-manager-next/backend/services/tally/service.js` (+ `models.js`)

**Interfaces:**
- Consumes: `tally.NewService`, `tally.Service.*`
- Produces: `rt.Tally` registered in Wails `application.Service` list, `SwitchDatabase` `SetDB` wiring, exhaustive `readonly_guard_test.go` check, and typed frontend `tallyService` wrapper.

- [ ] **Step 1: Add failing `readonly_guard_test.go` coverage for `tally.Service`**

Update `readonly_guard_test.go` to register `rt.Tally`, assert via `reflect.TypeOf(rt.Tally)` that every exported Wails-bound method of `tally.Service` (excluding `SetDB` / `RecoverInterruptedPushes` non-RPC helpers if unexported or listed in excluded set, or better: check all bound `guard.idToFQN` entries for `services/tally.Service`) is explicitly listed in either `readOnlyAllowedMethods` or `tallyReadOnlyBlockedMethods`, and assert HTTP calls to `PushVoucher`, `RunSafetyCheck`, `TestConnection`, `VerifyPushStatus`, `SyncFromTally`, `ExportVoucherXML`, and `ResetPushLock` return `403` when `IMPORT_MANAGER_READ_ONLY=1` while `ListEligibleShipments` and `PreviewShipmentVouchers` return `200`.

- [ ] **Step 2: Run root tests to verify failure**

Run: `$env:CGO_ENABLED="1"; go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" .`
Expected: FAIL (`rt.Tally undefined` / missing methods in `readOnlyAllowedMethods`).

- [ ] **Step 3: Wire `bootstrap.go`, `main.go`, `readonly_guard_dev.go`, generate Wails bindings, and create `tally-service.ts`**

- In `backend/app/bootstrap/bootstrap.go`: add `Tally *tally.Service` to `Runtime`, construct `tallySvc`, call `tallySvc.RecoverInterruptedPushes()` at init (when not read-only or handle gracefully if read-only mode), and call `r.Tally.SetDB(newDB, activeCompID)` inside `SwitchDatabase`.
- In `main.go`: register `application.NewService(rt.Tally)` in `services`.
- In `readonly_guard_dev.go`: add the 7 read-only local `tally.Service` methods (`GetCachedMasters`, `GetMappings`, `GetSettings`, `IsPushInProgress`, `ListEligibleShipments`, `ListPushLogs`, `PreviewShipmentVouchers`) to `readOnlyAllowedMethods`.
- Regenerate bindings: `wails3 generate bindings` (if `wails3` is on PATH; verify generated files under `frontend/bindings/`).
- Create `frontend/src/services/tally-service.ts` wrapping raw bindings with `wrapServiceBindings`.

- [ ] **Step 4: Run Go root + bootstrap tests to verify pass**

Run: `$env:CGO_ENABLED="1"; go test -tags "json1,sqlite_fts5,sqlite_foreign_keys" -race . ./backend/app/bootstrap/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add main.go backend/app/bootstrap/bootstrap.go readonly_guard_dev.go readonly_guard_test.go frontend/src/services/tally-service.ts frontend/bindings/
git commit -m "feat(tally): wire Wails service, company switching, and read-only guard"
```

---

### Task 6: Frontend Navigation, Tally Name Mapping & Audit Log UI (`/tally-mapping`)

**Files:**
- Create: `frontend/src/pages/TallyMappingPage.tsx`
- Create: `frontend/src/components/tally/TallyAuditLogTab.tsx`
- Modify: `frontend/src/components/layout/AppShell.tsx:120-165`
- Modify: `frontend/src/App.tsx:25-185`
- Create: `frontend/src/pages/TallyMapping.test.tsx`

**Interfaces:**
- Consumes: `tallyService` (`GetSettings`, `SaveSettings`, `GetMappings`, `SaveMappings`, `GetCachedMasters`, `TestConnection`, `SyncFromTally`, `ListPushLogs`, `VerifyPushStatus`, `ResetPushLock`), `useAuth` (`hasPermission('tally.push')`, `session.role`), `CompanyContext` (`isSwitching`)
- Produces: Routes `/tally-mapping` & `/tally-push`, sidebar group `Tally Prime`, and Mapping/Audit components.

- [ ] **Step 1: Write failing Vitest tests in `frontend/src/pages/TallyMapping.test.tsx`**

Test:
1. Renders Connection & Company Lock card with port 9000 / LAN firewall help text, **Test & Sync from Tally**, and **Use Currently Open Tally Company** button populating `tallyCompanyGuid` + `tallyCompanyName`.
2. Displays bill-wise warning badge when mapped Supplier or `Customs Duty Advance` has `isBillwiseOn === false` in synced cache (with no manual override toggle), and warns if selected Voucher Type has `numberingMethod === "Manual"`.
3. Disables **Enable Live Push (Phase 1b)** toggle for non-Administrator roles (`Manager`/`Operator`).
4. Supplier Mapping & Category Mapping edits require clicking **Save Mappings** (auto-suggest does not auto-save).
5. Audit Log Tab displays `UNKNOWN` (`Verify in Tally`) and `INCIDENT` (`Reset Push Lock` requiring reason) action buttons.

- [ ] **Step 2: Run Vitest to verify failure**

Run: `cd frontend; npm test -- src/pages/TallyMapping.test.tsx`
Expected: FAIL (`Cannot find module '@/pages/TallyMappingPage'`).

- [ ] **Step 3: Implement `TallyMappingPage.tsx`, `TallyAuditLogTab.tsx`, `AppShell.tsx`, and `App.tsx`**

- Add `Tally Prime` group in `AppShell.tsx` (`Tally Voucher Push` → `/tally-push`, `Tally Name Mapping` → `/tally-mapping`), desktop-only. Also show `"Waiting for Tally push to finish"` indicator if a company switch waits on `IsPushInProgress()`.
- Implement `TallyMappingPage.tsx` (Settings & Company Lock card, Voucher/Ref/Ledger dropdowns populated from `GetCachedMasters`, Supplier & Goods Category mapping tables, `TallyAuditLogTab`).
- Add lazy routes `/tally-mapping` and `/tally-push` in `App.tsx` guarded by `<RequirePermission permission="data.read">`.

- [ ] **Step 4: Run Vitest & TypeScript check to verify pass**

Run: `cd frontend; npm run type-check; npm test -- src/pages/TallyMapping.test.tsx`
Expected: PASS (0 TS errors, all tests passing).

- [ ] **Step 5: Commit**

```powershell
git add frontend/src/pages/TallyMappingPage.tsx frontend/src/components/tally/TallyAuditLogTab.tsx frontend/src/components/layout/AppShell.tsx frontend/src/App.tsx frontend/src/pages/TallyMapping.test.tsx
git commit -m "feat(tally): add Tally Name Mapping page, navigation, and audit log tab"
```

---

### Task 7: Frontend Tally Voucher Push Queue, Preview Dialog & Reconciled BOE Link (`/tally-push`)

**Files:**
- Create: `frontend/src/pages/TallyPushPage.tsx`
- Create: `frontend/src/components/tally/TallyVoucherPreviewDialog.tsx`
- Modify: `frontend/src/pages/ReconciledBOEPage.tsx:460-490`
- Create: `frontend/src/pages/TallyPush.test.tsx`

**Interfaces:**
- Consumes: `tallyService` (`ListEligibleShipments`, `PreviewShipmentVouchers`, `RunSafetyCheck`, `ExportVoucherXML`, `PushVoucher`, `PushBothVouchers`, `VerifyPushStatus`, `ResetPushLock`), `useSearchParams` (`?shipmentId=...`)
- Produces: `/tally-push` queue page, Excel-style Preview & Push modal, and `"Preview for Tally"` deep-link button in `ReconciledBOEPage.tsx`.

- [ ] **Step 1: Write failing Vitest tests in `frontend/src/pages/TallyPush.test.tsx`**

Test:
1. Queue renders eligible (`Ready`), ineligible (`Awaiting BOE Data`, `BCD override`), `Pending import in Tally`, `Pushed`, `Verify in Tally (Unknown)`, `Incident (Altered in Tally)`, and `Changed after push` (showing field diff) rows cleanly.
2. Opening Preview Dialog renders separate **Invoice Entry (`Purchase`)** and **BOE Entry (`Import Purchases`)** tabs with exact columns (`Voucher Type | Date | Ledger | Ref No | Ref Type | Dr/Cr | Amount (INR) | Narration`), whole-INR amounts with no decimals, `"0 (omitted in XML)"` indicator when a CEPA `Dr` line is `0`, non-blocking `invoiceValue != TotalInvoiceValue` cross-check warning banner, and `Reset to Default` for editable `Voucher Date` / `Refs` / `Narration`.
3. `Confirm & Push to Tally` stays disabled when `livePushEnabled === false` (Phase 1a) or safety checks fail; `Download Tally XML` triggers XML download and shows `"Books period not verified (offline XML export)"` plus target Tally company name.
4. `Push Both` calls `PushBothVouchers` and displays independent per-voucher outcome banners (e.g., Invoice `PUSHED`, BOE `FAILED`).

- [ ] **Step 2: Run Vitest to verify failure**

Run: `cd frontend; npm test -- src/pages/TallyPush.test.tsx`
Expected: FAIL (`Cannot find module '@/pages/TallyPushPage'`).

- [ ] **Step 3: Implement `TallyPushPage.tsx`, `TallyVoucherPreviewDialog.tsx`, and `ReconciledBOEPage.tsx` link**

- Build queue table with search/status filter and `?shipmentId=` auto-open support.
- Build `TallyVoucherPreviewDialog.tsx` with independent Invoice/BOE tabs, advisory `Run Safety Check` panel, `Download Tally XML` dialog notice, `Confirm & Push to Tally`, `Push Both`, `Verify in Tally`, and `INCIDENT` alert banner.
- Add `"Preview for Tally"` icon button on each reconciled row in `ReconciledBOEPage.tsx` navigating to `/tally-push?shipmentId=${row.shipmentId}`.

- [ ] **Step 4: Run full project test suite & type-check**

Run: `powershell -ExecutionPolicy Bypass -File scripts/test-all.ps1`
Expected: All Go tests (`-race`) and all frontend type-checks & Vitest suites PASS.

- [ ] **Step 5: Commit**

```powershell
git add frontend/src/pages/TallyPushPage.tsx frontend/src/components/tally/TallyVoucherPreviewDialog.tsx frontend/src/pages/ReconciledBOEPage.tsx frontend/src/pages/TallyPush.test.tsx
git commit -m "feat(tally): add Tally Push queue, preview safety dialog, and BOE deep-link"
```
